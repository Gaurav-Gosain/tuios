"""The conformance adapter of the Python SDK (section 13.2 of the spec).

Run the suite from the trp folder:

    go run ./cmd/trpconform -- python -m tuios_trp.conform
"""

from __future__ import annotations

import json
import sys
from typing import Any, TextIO

from . import frame
from .jsonmap import from_json, to_json
from .messages import MESSAGES

NAME = "tuios-trp (Python)"
OPS = ["roundtrip", "decode", "encode", "frames"]


def answer(req: dict[str, Any]) -> dict[str, Any]:
    op = req.get("op")
    if op == "hello":
        return {"name": NAME, "ops": OPS}
    if op in ("roundtrip", "decode"):
        cls = MESSAGES.get(req.get("message", ""))
        if cls is None:
            return {"error": "unknown message"}
        m = cls.decode(bytes.fromhex(req.get("hex", "")))
        canonical = m.encode()
        if op == "roundtrip":
            return {"hex": canonical.hex()}
        return {"value": to_json(cls.decode(canonical))}
    if op == "encode":
        m = from_json(req.get("message", ""), req.get("value") or {})
        return {"hex": m.encode().hex()}
    if op == "frames":
        b = bytes.fromhex(req.get("hex", ""))
        out = []
        while b:
            f, b = frame.parse(b)
            out.append({"type": f.type, "body_hex": f.body.hex()})
        return {"frames": out}
    return {"error": "unknown op"}


def serve(inp: TextIO, out: TextIO) -> None:
    for line in inp:
        if not line.strip():
            continue
        try:
            req = json.loads(line)
        except ValueError:
            req, resp = {}, {"error": "request is not JSON"}
        else:
            try:
                resp = answer(req)
            except Exception as e:  # every refusal is an answer, never a crash
                resp = {"error": str(e) or type(e).__name__}
        resp["id"] = req.get("id", 0) if isinstance(req, dict) else 0
        out.write(json.dumps(resp) + "\n")
        out.flush()


if __name__ == "__main__":
    serve(sys.stdin, sys.stdout)
