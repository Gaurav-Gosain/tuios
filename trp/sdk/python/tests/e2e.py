#!/usr/bin/env python3
"""End-to-end checks of the Python SDK, run by e2e/tui/trp_python_test.go.

    e2e.py reference --target URI --pin PIN --key KEY --stranger-key KEY --out FILE [--liar-target URI --liar-pin PIN]
    e2e.py tuios     --target URI --pin PIN --key KEY --stranger-key KEY --out FILE

"reference" runs against a server made of the Go session layer of tuios.dev/trp.
"tuios" runs against tuios server --listen and a daemon with session "work" and
window "py". Each check prints a PASS line. The run writes a JSON transcript
of what it sent and got to FILE, and exits 1 at the first failed check.
"""

from __future__ import annotations

import argparse
import asyncio
import json
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from tuios_trp import (  # noqa: E402
    Client,
    InputFull,
    InputLog,
    NotAuthorized,
    PinMismatch,
    VerbError,
    ProtocolError,
    load_key,
    parse_pin,
)
from tuios_trp.client import check_node  # noqa: E402
from tuios_trp.transport import pin_of_node  # noqa: E402

WRONG_PIN = "SHA256:" + "A" * 43

# The public key of RFC 8032 section 7.1, test 1, and the pin of that node id.
RFC8032_NODE = bytes.fromhex("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a")
RFC8032_PIN = "SHA256:BuP9j9opu2CrWVV95h7bCuzbIxE0vjDnW0Vfjht5L6k"


class Check(Exception):
    pass


class Run:
    def __init__(self, out: str):
        self.out = out
        self.t0 = time.monotonic()
        self.steps: list[dict] = []

    def note(self, step: str, **data) -> None:
        self.steps.append({"t": round(time.monotonic() - self.t0, 3), "step": step, **data})

    def ok(self, name: str, **data) -> None:
        self.note(name, result="pass", **data)
        print(f"PASS {name}", flush=True)

    def save(self, failed: str | None) -> None:
        Path(self.out).write_text(json.dumps({"failed": failed, "steps": self.steps}, indent=2, default=repr) + "\n")


def want(cond: bool, what: str) -> None:
    if not cond:
        raise Check(what)


def node_checks(run: Run, a, c: Client) -> None:
    want(len(c.node) == 32, f"the Welcome gave a node id of {len(c.node)} bytes")
    want(pin_of_node(c.node) == parse_pin(a.pin), "the node id does not give the pin")
    want(check_node(RFC8032_NODE, parse_pin(RFC8032_PIN)) == RFC8032_NODE, "the node id of RFC 8032 does not give its pin")
    want(check_node(b"", parse_pin(a.pin)) == b"", "an empty node id was not taken as none")
    for node, pin, err in ((RFC8032_NODE, parse_pin(a.pin), PinMismatch), (RFC8032_NODE[:31], parse_pin(RFC8032_PIN), ProtocolError)):
        try:
            check_node(node, pin)
        except err:
            pass
        else:
            raise Check(f"check_node took a node id of {len(node)} bytes for another pin")
    run.ok("node id", node=c.node.hex())


async def refusals(run: Run, a) -> None:
    try:
        c = await Client.connect(a.target, pin=WRONG_PIN, signers=[load_key(a.key)], timeout=15)
    except PinMismatch as e:
        run.ok("wrong pin", error=str(e))
    else:
        await c.close()
        raise Check("a server key that does not match the pin was trusted")
    try:
        c = await Client.connect(a.target, pin=a.pin, signers=[load_key(a.stranger_key)], timeout=15)
    except NotAuthorized as e:
        run.ok("unknown key", error=str(e))
    else:
        await c.close()
        raise Check("a key that is not in authorized_keys was let in")
    if a.liar_target:
        try:
            c = await Client.connect(a.liar_target, pin=a.liar_pin, signers=[load_key(a.key)], timeout=15)
        except PinMismatch as e:
            want("node id" in str(e), f"the refusal does not name the node id: {e}")
            run.ok("node id that gives another pin", error=str(e))
        else:
            await c.close()
            raise Check("a Welcome whose node id gives another pin was taken")


async def reference(run: Run, a) -> None:
    key = load_key(a.key)
    c = await Client.connect(a.target, pin=a.pin, signers=[key])
    run.note("connected", session=c.session_id.hex(), principal=c.principal, resumed=c.resumed)
    want(len(c.session_id) == 16 and c.principal.startswith("SHA256:"), "the Welcome has no session id or principal")
    want(not c.resumed, "a new session says it resumed")
    node_checks(run, a, c)

    params = {"n": 7, "text": "h\xe9llo", "list": [1, 2]}
    got = await c.call("echo", params)
    want(got == params, f"echo gave {got!r}, want {params!r}")
    try:
        await c.call("fail")
    except VerbError as e:
        want(e.code == "on_purpose" and "on purpose" in e.message, f"the verb error lost its text or code: {e!r}")
        run.note("verb error", message=e.message, code=e.code)
    else:
        raise Check("a failed verb did not raise VerbError")
    run.ok("verbs", echo=got)

    es = await c.subscribe({"types": ["tick"]})
    events = [ev async for ev in es]
    ns = [json.loads(ev.json)["n"] for ev in events]
    want(ns == [1, 2, 3] and all(ev.type == "tick" for ev in events), f"events {ns}, want [1, 2, 3]")
    run.ok("events", seqs=[ev.seq for ev in events])

    await c.call("open-pane", {"pane": "p1"})
    po = await c.next_pane_output(10)
    want(po.pane == "p1" and not po.gap, f"pane-output stream for {po.pane!r}, gap {po.gap}")
    inp = await c.open_input("p1")
    seq = inp.send("hello from python")
    await inp.wait_acked(seq)
    buf = b""
    while b"you typed: hello from python\n" not in buf:
        chunk = await asyncio.wait_for(po.read(), 10)
        want(chunk is not None, "the pane-output stream ended")
        buf += chunk
    want(po.seq == len(buf), f"the pane offset is {po.seq}, want {len(buf)}")
    run.ok("pane output and input", output=buf.decode(), seq=po.seq, acked=inp.log.acked)

    # The server pings every 200 ms and ends a session that is silent for two
    # intervals. The client pings every 15 s, so only its Pongs keep the session.
    await asyncio.sleep(1.5)
    got = await c.call("echo", {"after": "sleep"})
    want(got == {"after": "sleep"} and not c.closed, "the session did not live through 1.5 s of server pings")
    rtt = await c.ping(5)
    want(0 <= rtt < 1.0, f"the round trip of a ping is {rtt}")
    run.ok("heartbeat", rtt=rtt)

    token, sid, held = c.resume_token, c.session_id, po.seq
    log = inp.log
    await c.close()
    c = await Client.connect(a.target, pin=a.pin, signers=[key], resume_token=token, panes=[("p1", held)])
    want(c.resumed and c.session_id == sid, f"resumed {c.resumed}, session {c.session_id.hex()}, want {sid.hex()}")
    po = await c.next_pane_output(10)
    want(po.seq == held and not po.gap, f"the resumed stream starts at {po.seq} gap {po.gap}, want {held}")
    buf = b""
    while b"after resume\n" not in buf:
        chunk = await asyncio.wait_for(po.read(), 10)
        want(chunk is not None, "the resumed pane-output stream ended")
        buf += chunk
    inp = await c.open_input("p1", log=log)
    seq = inp.send("second")
    want(seq == 2, f"the input seq after the resume is {seq}, want 2")
    await inp.wait_acked(seq)
    run.ok("resume", session=sid.hex(), from_seq=held, output=buf.decode())

    # More input than the log holds, typed with no stream. The server must
    # write what the log kept, and take a key typed after that. A log that
    # drops its oldest input makes a hole in the seqs: the server then ends
    # each input stream with a protocol error.
    full = InputLog()
    typed, refused = InputLog.MAX_HELD + 900, 0
    for i in range(typed):
        try:
            full.add(b"k%05d" % (i + 1))
        except InputFull:
            refused += 1
    kept = len(full.held)
    want(0 < kept < typed, f"the log holds {kept} of {typed} inputs, so it has no limit to check")
    inp = await c.open_input("p2", log=full)
    try:
        await inp.wait_acked(kept, 20)
    except ConnectionError as e:
        want(False, f"the server ended the input stream of a full log: {e} (acked {full.acked} of {kept})")
    want(refused == typed - kept, f"the log refused {refused} inputs, want {typed - kept}")
    seq = inp.send("after the full log")
    want(seq == kept + 1, f"the input seq after the full log is {seq}, want {kept + 1}")
    await inp.wait_acked(seq)
    run.ok("input log full", typed=typed, kept=kept, refused=refused, acked=full.acked)
    await c.close()

    await refusals(run, a)


async def against_tuios(run: Run, a) -> None:
    c = await Client.connect(a.target, pin=a.pin, signers=[load_key(a.key)])
    run.note("connected", session=c.session_id.hex(), principal=c.principal, target_session=c.session)
    node_checks(run, a, c)
    sessions = await c.call("list-sessions")
    names = [s.get("name") for s in sessions.get("sessions", [])]
    want("work" in names, f"list-sessions gave {names}")
    windows = (await c.call("list-windows", {"session": "work"})).get("windows", [])
    labels = [w.get("custom_name") or w.get("name") or w.get("title") for w in windows]
    want("py" in labels, f"list-windows has no window py: {labels}")
    run.ok("sessions", sessions=names, windows=labels)

    ps = await c.stream_pane("py")
    run.note("stream-pane", info=ps.info)
    ps.write("echo trp-sdk-$((6*7))\r")
    text = await ps.expect("trp-sdk-42", 15)
    run.ok("stream-pane", mode=ps.info.get("mode"), seq=ps.seq, size=[ps.cols, ps.rows], tail=text[-200:].decode("utf-8", "replace"))
    await ps.close()

    try:
        await c.call("list-windows", {"session": "no-such-session"})
    except VerbError as e:
        want(e.code == "session_not_found", f"the daemon error code is {e.code!r}")
        run.ok("daemon error", code=e.code, message=e.message)
    else:
        raise Check("a verb on a session that does not exist did not fail")

    es = await c.subscribe({"session": "work", "types": ["window-created"]})
    created = await c.call("new-window", {"session": "work", "name": "py-events"})
    ev = await es.next(15)
    body = json.loads(ev.json)
    want(ev.type == "window-created", f"the first event is {ev.type!r}")
    run.ok("events", event=body, new_window=created)
    await c.close()

    await refusals(run, a)


async def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("mode", choices=["reference", "tuios"])
    ap.add_argument("--target", required=True)
    ap.add_argument("--pin", required=True)
    ap.add_argument("--key", required=True)
    ap.add_argument("--stranger-key", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--liar-target", help="a server whose Welcome names another node id")
    ap.add_argument("--liar-pin")
    a = ap.parse_args()
    run = Run(a.out)
    try:
        await (reference(run, a) if a.mode == "reference" else against_tuios(run, a))
    except Exception as e:
        run.save(f"{type(e).__name__}: {e}")
        print(f"FAIL: {type(e).__name__}: {e}", flush=True)
        return 1
    run.save(None)
    print(f"transcript: {a.out}")
    return 0


if __name__ == "__main__":
    sys.exit(asyncio.run(main()))
