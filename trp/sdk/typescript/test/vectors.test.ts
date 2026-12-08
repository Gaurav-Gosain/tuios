// The conformance vectors of trp/testdata/vectors, run in Node without Go.
// The Go runner (trp/cmd/trpconform) runs the same vectors through
// src/conform.ts; this test keeps the check one command away.

import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { answer } from "../src/conform.ts";

const dir = join(import.meta.dirname, "../../../testdata/vectors");
const index = JSON.parse(readFileSync(join(dir, "index.json"), "utf8")) as { files: string[] };

for (const name of index.files) {
  const v = JSON.parse(readFileSync(join(dir, name), "utf8")) as Record<string, any>;
  const hex = v.input_hex as string;
  test(name, () => {
    switch (v.kind) {
      case "message": {
        assert.equal(answer({ op: "roundtrip", message: v.message, hex }).hex, hex);
        assert.deepEqual(answer({ op: "decode", message: v.message, hex }).value, v.value);
        assert.equal(answer({ op: "encode", message: v.message, value: v.value }).hex, hex);
        break;
      }
      case "decode":
        assert.equal(answer({ op: "roundtrip", message: v.message, hex }).hex, v.canonical_hex);
        break;
      case "reject":
        assert.throws(() => answer({ op: "roundtrip", message: v.message, hex }));
        break;
      case "frames":
        if (v.error) {
          assert.throws(() => answer({ op: "frames", hex }));
        } else {
          assert.deepEqual(answer({ op: "frames", hex }).frames, v.frames);
        }
        break;
      default:
        assert.fail("unknown vector kind " + v.kind);
    }
  });
}
