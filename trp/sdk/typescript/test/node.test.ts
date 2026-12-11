// Welcome.node against the pin (section 5.2 of the spec).

import { test } from "node:test";
import assert from "node:assert/strict";
import { PinMismatch, ProtocolError, checkNode, fromHex, parsePin } from "../src/node.ts";

// The public key of RFC 8032 section 7.1, test 1, and the pin that
// tuios.dev/trp/transport gives for that node id.
const NODE = fromHex("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a");
const PIN = parsePin("SHA256:BuP9j9opu2CrWVV95h7bCuzbIxE0vjDnW0Vfjht5L6k");

test("a node id that gives the pin is kept", async () => {
  assert.deepEqual(await checkNode(NODE, PIN), NODE);
});

test("an empty node id is taken as none", async () => {
  assert.equal((await checkNode(new Uint8Array(0), PIN)).length, 0);
});

test("a node id that gives another pin is refused", async () => {
  const other = PIN.slice();
  other[0] = other[0]! ^ 1;
  await assert.rejects(checkNode(NODE, other), PinMismatch);
});

test("a node id that is not 32 bytes is refused", async () => {
  await assert.rejects(checkNode(NODE.slice(0, 31), PIN), ProtocolError);
});
