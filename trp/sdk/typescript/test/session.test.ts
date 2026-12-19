// Session tests against a scripted server (fakeserver.ts) on the real TCP
// carrier: input across a server restart, streams of a family the client
// does not take, and the events stream of a subscribe that timed out.

import { test } from "node:test";
import assert from "node:assert/strict";
import { Family, Type, encode as encodeFrame } from "../src/frame.ts";
import { InputLog, TimeoutError, fromUTF8, messages, utf8 } from "../src/node.ts";
import { FakeServer, STREAM_WINDOW } from "./fakeserver.ts";
import type { ServerStream } from "./fakeserver.ts";

const SESSION_A = new Uint8Array(16).fill(0xa);
const SESSION_B = new Uint8Array(16).fill(0xb);

async function inputs(s: ServerStream, n: number): Promise<messages.Input[]> {
  const out: messages.Input[] = [];
  for (let i = 0; i < n; i++) out.push(messages.Input.decode((await s.frame(Type.INPUT)).body));
  return out;
}

async function cutAfterTwoKeys(srv: FakeServer, log: InputLog): Promise<Uint8Array> {
  const { c, peer } = await srv.connect({ sessionId: SESSION_A });
  const inp = await c.openInput("p1", { log });
  const [s, op] = await peer.accept();
  assert.equal(op.family, Family.INPUT);
  inp.send("a");
  inp.send("b");
  const got = await inputs(s, 2);
  assert.deepEqual(got.map((i) => i.seq), [1n, 2n]);
  s.write(Type.INPUT_ACK, messages.InputAck.encode(messages.InputAck.create({ seq: 1n })));
  await inp.waitAcked(1n);
  const token = c.resumeToken;
  peer.close();
  await c.waitClosed();
  return token;
}

test("held input starts again from seq 1 when the server starts a new session", async () => {
  const srv1 = await FakeServer.start();
  const srv2 = await FakeServer.start();
  try {
    const log = new InputLog();
    const token = await cutAfterTwoKeys(srv1, log);
    // The server restarted: it no longer holds the session.
    const { c, peer } = await srv2.connect({ sessionId: SESSION_B, resumed: false }, { resumeToken: token });
    assert.equal(c.resumed, false);
    const inp = await c.openInput("p1", { log });
    const [s] = await peer.accept();
    const [held] = await inputs(s, 1);
    assert.equal(held!.seq, 1n, "the held input keeps its old seq");
    assert.equal(fromUTF8(held!.data), "b");
    assert.equal(inp.send("c"), 2n);
    c.close();
  } finally {
    srv1.close();
    srv2.close();
  }
});

test("held input keeps its seq when the server resumes the session", async () => {
  const srv = await FakeServer.start();
  try {
    const log = new InputLog();
    const token = await cutAfterTwoKeys(srv, log);
    const { c, peer } = await srv.connect({ sessionId: SESSION_A, resumed: true }, { resumeToken: token });
    const inp = await c.openInput("p1", { log });
    const [s] = await peer.accept();
    const [held] = await inputs(s, 1);
    assert.equal(held!.seq, 2n);
    assert.equal(inp.send("c"), 3n);
    c.close();
  } finally {
    srv.close();
  }
});

async function refused(s: ServerStream): Promise<number> {
  const e = messages.Error.decode((await s.frame(Type.ERROR)).body);
  await s.until(() => (s.fin ? true : undefined), 5000, "the FIN of stream " + s.id);
  return e.code;
}

test("a stream of a family the client does not take leaves the stream table", async () => {
  const srv = await FakeServer.start();
  try {
    const { c, peer } = await srv.connect();
    // The carrier takes at most 256 open server streams. Each of these has
    // bytes after its StreamOpen that the client never reads.
    const junk = new Uint8Array(4096);
    const first: ServerStream[] = [];
    for (let i = 0; i < 256; i++) {
      const s = peer.open({ family: Family.TRANSFER });
      s.writeRaw(junk);
      s.end();
      first.push(s);
    }
    for (const s of first) await refused(s);
    const next = peer.open({ family: Family.TRANSFER });
    next.writeRaw(junk);
    next.end();
    await peer.until(() => (next.frames.length > 0 || next.reset || peer.recs.some((r) => r.type === 4 && r.id === next.id) ? true : undefined), 3000, "an answer on stream 257");
    assert.equal(peer.recs.some((r) => r.type === 4 && r.id === next.id), false, "the client reset stream 257");
    // Spec 4.1: the receiver of an unknown family sends Error with code PROTOCOL.
    assert.equal(await refused(next), 1);
    c.close();
  } finally {
    srv.close();
  }
});

test("bytes on a refused stream go back to the connection window", async () => {
  const srv = await FakeServer.start();
  try {
    const { c, peer } = await srv.connect();
    // 15 streams of almost a full stream window: 15 MiB of the 16 MiB
    // connection window. The server may send no more until the client gives
    // the window back, and a Pong or a VerbResult waits behind it.
    const fill = new Uint8Array(STREAM_WINDOW - 64);
    const ss: ServerStream[] = [];
    for (let i = 0; i < 15; i++) {
      const s = peer.open({ family: Family.GRAPHICS });
      s.writeRaw(fill);
      ss.push(s);
    }
    for (const s of ss) await refused(s);
    await peer.until(() => (peer.connWindow() > 16 << 20 ? true : undefined), 3000, "a connection WINDOW above 16 MiB");
    c.close();
  } finally {
    srv.close();
  }
});

async function verbID(ctl: ServerStream): Promise<bigint> {
  return messages.Verb.decode((await ctl.frame(Type.VERB)).body).id;
}

function event(): Uint8Array {
  return messages.Event.encode(messages.Event.create({ kind: "test" } as Partial<messages.Event>));
}

test("the events stream of a subscribe that timed out is ended", async () => {
  const srv = await FakeServer.start();
  try {
    const { c, peer, ctl } = await srv.connect();
    const sub = c.subscribe({}, 300);
    const id = await verbID(ctl);
    await assert.rejects(sub, TimeoutError);
    const s = peer.open({ family: Family.EVENTS, transfer: id });
    s.write(Type.EVENT, event());
    await s.until(() => (s.reset || s.stopped ? true : undefined), 3000, "the client to end the events stream");
    assert.equal((c as unknown as { events: Map<bigint, unknown> }).events.size, 0);
    c.close();
  } finally {
    srv.close();
  }
});

test("an events stream that came before the subscribe timed out is ended", async () => {
  const srv = await FakeServer.start();
  try {
    const { c, peer, ctl } = await srv.connect();
    const sub = c.subscribe({}, 500);
    const id = await verbID(ctl);
    const s = peer.open({ family: Family.EVENTS, transfer: id });
    s.write(Type.EVENT, event());
    await assert.rejects(sub, TimeoutError);
    await s.until(() => (s.reset || s.stopped ? true : undefined), 3000, "the client to end the events stream");
    assert.equal((c as unknown as { events: Map<bigint, unknown> }).events.size, 0);
    c.close();
  } finally {
    srv.close();
  }
});

void encodeFrame;
void utf8;
