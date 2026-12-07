#!/usr/bin/env python3
"""Connect to a tuios server over TRP, list the panes of a session and read one.

    tuios server --listen :7878          # on the server, prints the pin
    python examples/list_and_read.py tuios://HOST:7878/SESSION --pin SHA256:...

The client proves the keys of ssh-agent and ~/.ssh/id_ed25519, id_ecdsa and
id_rsa, or the key that --key names. The server must hold the key in
authorized_keys.
"""

from __future__ import annotations

import argparse
import asyncio
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from tuios_trp import Client, Exit, Output, Snapshot, load_key  # noqa: E402

ANSI = re.compile(rb"\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]")


def plain(b: bytes) -> str:
    return ANSI.sub(b"", b).decode("utf-8", "replace")


async def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("target", help="tuios://HOST[:PORT]/SESSION")
    ap.add_argument("--pin", required=True, help="the pin of the server key, SHA256:...")
    ap.add_argument("--key", help="an SSH private key file to prove")
    ap.add_argument("--window", help="the pane to read, by id or name (default: the first pane)")
    ap.add_argument("--type", dest="text", help="type this text into the pane, then show what the pane prints")
    ap.add_argument("--follow", type=float, default=0, help="print the output of the pane for this many seconds")
    args = ap.parse_args()

    signers = [load_key(args.key)] if args.key else None
    async with await Client.connect(args.target, pin=args.pin, signers=signers) as c:
        print(f"connected: session {c.session_id.hex()}, key {c.principal}")
        params = {"session": c.session} if c.session else {}
        windows = (await c.call("list-windows", params)).get("windows") or []
        print(f"{len(windows)} panes:")
        for w in windows:
            name = w.get("custom_name") or w.get("name") or "-"
            print(f"  {w.get('id', '')[:8]}  {name:<16} {w.get('title', '')}")
        if not windows:
            return 0
        window = args.window or windows[0]["id"]

        cap = await c.call("capture-pane", {**params, "window": window, "trim": True})
        print(f"--- capture-pane {window[:8]} ---")
        print(cap.get("content", "").rstrip("\n"))

        ps = await c.stream_pane(window)
        print(f"--- stream-pane {window[:8]}: {ps.info.get('mode')} at seq {ps.seq}, {ps.cols}x{ps.rows} ---")
        if args.text is not None:
            ps.write(args.text + "\r")
        loop = asyncio.get_running_loop()
        end = loop.time() + max(args.follow, 2.0 if args.text is not None else 0.5)
        while (left := end - loop.time()) > 0:
            try:
                f = await ps.next(timeout=left)
            except TimeoutError:
                break
            if f is None:
                break
            if isinstance(f, (Snapshot, Output)):
                sys.stdout.write(plain(f.data))
                sys.stdout.flush()
            elif isinstance(f, Exit):
                print(f"\n[the pane stream ended: {f.reason}]")
                break
        print()
        await ps.close()
    return 0


if __name__ == "__main__":
    sys.exit(asyncio.run(main()))
