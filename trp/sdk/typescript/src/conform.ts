// The conformance adapter of the TypeScript SDK (section 13.2 of the spec).
//
// Run the suite from the trp folder:
//
//   go run ./cmd/trpconform -- node sdk/typescript/src/conform.ts

import { createInterface } from "node:readline";
import { messageType } from "./codec.ts";
import { fromJSONOf, toJSONOf } from "./jsonmap.ts";
import * as frame from "./frame.ts";
import { fromHex, toHex } from "./bytes.ts";
import "./messages.ts";

export const NAME = "tuios-trp (TypeScript)";
export const OPS = ["roundtrip", "decode", "encode", "frames"];

type Obj = Record<string, unknown>;

export function answer(req: Obj): Obj {
  const op = req.op;
  if (op === "hello") return { name: NAME, ops: OPS };
  if (op === "roundtrip" || op === "decode") {
    const name = String(req.message ?? "");
    const t = messageType(name);
    if (!t) return { error: "unknown message" };
    const m = t.decode(fromHex(String(req.hex ?? "")));
    const canonical = t.encode(m);
    if (op === "roundtrip") return { hex: toHex(canonical) };
    return { value: toJSONOf(name, t.decode(canonical)) };
  }
  if (op === "encode") {
    const name = String(req.message ?? "");
    const t = messageType(name);
    if (!t) return { error: "unknown message" };
    return { hex: toHex(t.encode(fromJSONOf(name, (req.value as Obj) ?? {}))) };
  }
  if (op === "frames") {
    let b = fromHex(String(req.hex ?? ""));
    const out: Obj[] = [];
    while (b.length > 0) {
      const [f, rest] = frame.parse(b);
      out.push({ type: f.type, body_hex: toHex(f.body) });
      b = rest;
    }
    return { frames: out };
  }
  return { error: "unknown op" };
}

async function serve(): Promise<void> {
  const rl = createInterface({ input: process.stdin, crlfDelay: Infinity });
  for await (const line of rl) {
    if (!line.trim()) continue;
    let req: Obj = {};
    let resp: Obj;
    try {
      req = JSON.parse(line) as Obj;
      try {
        resp = answer(req);
      } catch (e) {
        // Every refusal is an answer, never a crash.
        resp = { error: (e as Error).message || String(e) };
      }
    } catch {
      resp = { error: "request is not JSON" };
    }
    resp.id = typeof req === "object" && req !== null ? (req.id ?? 0) : 0;
    process.stdout.write(JSON.stringify(resp) + "\n");
  }
}

if (import.meta.main) await serve();
