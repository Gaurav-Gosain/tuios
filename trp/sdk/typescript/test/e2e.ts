// End-to-end checks of the TypeScript SDK, run by e2e/tui/trp_typescript_test.go.
//
//   node test/e2e.ts reference --target URI --pin PIN --key KEY --stranger-key KEY --out FILE [--liar-target URI --liar-pin PIN]
//   node test/e2e.ts tuios     --target URI --pin PIN --key KEY --stranger-key KEY --out FILE
//
// "reference" runs against a server made of the Go session layer of
// tuios.dev/trp. "tuios" runs against tuios server --listen and a daemon with
// session "work" and window "ts". Each check prints a PASS line. The run
// writes a JSON transcript of what it sent and got to FILE, and exits 1 at
// the first failed check.

import { writeFileSync } from "node:fs";
import { parseArgs } from "node:util";
import { InputFull, InputLog, NotAuthorized, PinMismatch, VerbError, connect, fromUTF8, loadKey, parsePin, pinOfNode, toHex } from "../src/node.ts";
import type { Client, PaneOutput } from "../src/node.ts";

const WRONG_PIN = "SHA256:" + "A".repeat(43);

class Check extends Error {}

const t0 = performance.now();
const steps: Record<string, unknown>[] = [];

function note(step: string, data: Record<string, unknown> = {}): void {
  steps.push({ t: Math.round(performance.now() - t0) / 1000, step, ...data });
}

function ok(name: string, data: Record<string, unknown> = {}): void {
  note(name, { result: "pass", ...data });
  console.log("PASS " + name);
}

function want(cond: boolean, what: string): asserts cond {
  if (!cond) throw new Check(what);
}

function save(out: string, failed: string | null): void {
  const replacer = (_: string, v: unknown) => (typeof v === "bigint" ? v.toString() : v instanceof Uint8Array ? toHex(v) : v);
  writeFileSync(out, JSON.stringify({ failed, steps }, replacer, 2) + "\n");
}

const { positionals, values: a } = parseArgs({
  allowPositionals: true,
  options: {
    target: { type: "string" },
    pin: { type: "string" },
    key: { type: "string" },
    "stranger-key": { type: "string" },
    out: { type: "string" },
    "liar-target": { type: "string" },
    "liar-pin": { type: "string" },
  },
});
const mode = positionals[0];
const target = a.target!;
const pin = a.pin!;

async function nodeChecks(c: Client): Promise<void> {
  want(c.node.length === 32, "the Welcome gave a node id of " + c.node.length + " bytes");
  want(toHex(await pinOfNode(c.node)) === toHex(parsePin(pin)), "the node id does not give the pin");
  ok("node id", { node: c.node });
}

async function refusals(): Promise<void> {
  try {
    const c = await connect(target, { pin: WRONG_PIN, signers: [loadKey(a.key!)], timeoutMs: 15_000 });
    c.close();
    throw new Check("a server key that does not match the pin was trusted");
  } catch (e) {
    if (!(e instanceof PinMismatch)) throw e;
    ok("wrong pin", { error: e.message });
  }
  try {
    const c = await connect(target, { pin, signers: [loadKey(a["stranger-key"]!)], timeoutMs: 15_000 });
    c.close();
    throw new Check("a key that is not in authorized_keys was let in");
  } catch (e) {
    if (!(e instanceof NotAuthorized)) throw e;
    ok("unknown key", { error: e.message });
  }
  if (a["liar-target"]) {
    try {
      const c = await connect(a["liar-target"], { pin: a["liar-pin"]!, signers: [loadKey(a.key!)], timeoutMs: 15_000 });
      c.close();
      throw new Check("a Welcome whose node id gives another pin was taken");
    } catch (e) {
      if (!(e instanceof PinMismatch)) throw e;
      want(e.message.includes("node id"), "the refusal does not name the node id: " + e.message);
      ok("node id that gives another pin", { error: e.message });
    }
  }
}

async function readUntil(po: PaneOutput, needle: string): Promise<string> {
  let buf = "";
  while (!buf.includes(needle)) {
    const chunk = await po.read(10_000);
    want(chunk !== null, "the pane-output stream ended");
    buf += fromUTF8(chunk);
  }
  return buf;
}

async function reference(): Promise<void> {
  const key = loadKey(a.key!);
  let c: Client = await connect(target, { pin, signers: [key] });
  note("connected", { session: c.sessionId, principal: c.principal, resumed: c.resumed });
  want(c.sessionId.length === 16 && c.principal.startsWith("SHA256:"), "the Welcome has no session id or principal");
  want(c.principal === c.keyFingerprint, "the principal " + c.principal + " is not the key " + c.keyFingerprint);
  await nodeChecks(c);
  want(!c.resumed, "a new session says it resumed");

  const params = { n: 7, text: "h\xe9llo", list: [1, 2] };
  const got = await c.call("echo", params);
  want(JSON.stringify(got) === JSON.stringify(params), "echo gave " + JSON.stringify(got));
  try {
    await c.call("fail");
    throw new Check("a failed verb did not throw VerbError");
  } catch (e) {
    if (!(e instanceof VerbError)) throw e;
    want(e.code === "on_purpose" && e.message.includes("on purpose"), "the verb error lost its text or code: " + e.message + " " + e.code);
    note("verb error", { message: e.message, code: e.code });
  }
  ok("verbs", { echo: got });

  const es = await c.subscribe({ types: ["tick"] });
  const ns: number[] = [];
  const seqs: bigint[] = [];
  for await (const ev of es) {
    want(ev.type === "tick", "event type " + ev.type);
    ns.push((JSON.parse(fromUTF8(ev.json)) as { n: number }).n);
    seqs.push(ev.seq);
  }
  want(JSON.stringify(ns) === "[1,2,3]", "events " + JSON.stringify(ns) + ", want [1,2,3]");
  ok("events", { seqs });

  await c.call("open-pane", { pane: "p1" });
  let po = await c.nextPaneOutput(10_000);
  want(po.pane === "p1" && !po.gap, "pane-output stream for " + po.pane + ", gap " + po.gap);
  let inp = await c.openInput("p1");
  let seq = inp.send("hello from typescript");
  await inp.waitAcked(seq);
  let buf = await readUntil(po, "you typed: hello from typescript\n");
  want(po.seq === BigInt(new TextEncoder().encode(buf).length), "the pane offset is " + po.seq);
  ok("pane output and input", { output: buf, seq: po.seq, acked: inp.log.acked });

  // The server pings every 500 ms and ends a session that is silent for two
  // intervals. The client pings every 15 s, so only its Pongs keep the session.
  await new Promise((r) => setTimeout(r, 1500));
  const after = await c.call("echo", { after: "sleep" });
  want(after.after === "sleep" && !c.closed, "the session did not live through 1.5 s of server pings");
  const rtt = await c.ping(5000);
  want(rtt >= 0 && rtt < 1000, "the round trip of a ping is " + rtt + " ms");
  ok("heartbeat", { rtt_ms: rtt });

  // 40 echoes of 512 KiB move 20 MiB each way on the control stream: past the
  // 1 MiB window of a stream and the 16 MiB window of the TCP connection, so
  // both sides must send window updates for the run to finish.
  const blob = "x".repeat(512 << 10);
  const t1 = performance.now();
  for (let i = 0; i < 40; i++) {
    const back = await c.call("echo", { i, blob });
    want(back.i === i && back.blob.length === blob.length, "echo " + i + " of the bulk run came back wrong");
  }
  ok("flow control", { mib_each_way: 20, ms: Math.round(performance.now() - t1) });

  const token = c.resumeToken;
  const sid = toHex(c.sessionId);
  const held = po.seq;
  const log = inp.log;
  c.close();
  c = await connect(target, { pin, signers: [key], resumeToken: token, panes: [["p1", held]] });
  want(c.resumed && toHex(c.sessionId) === sid, "resumed " + c.resumed + ", session " + toHex(c.sessionId) + ", want " + sid);
  po = await c.nextPaneOutput(10_000);
  want(po.seq === held && !po.gap, "the resumed stream starts at " + po.seq + " gap " + po.gap + ", want " + held);
  buf = await readUntil(po, "after resume\n");
  inp = await c.openInput("p1", { log });
  seq = inp.send("second");
  want(seq === 2n, "the input seq after the resume is " + seq + ", want 2");
  await inp.waitAcked(seq);
  ok("resume", { session: sid, from_seq: held, output: buf });

  // More input than the log holds, typed with no stream. The server must
  // write what the log kept, and take a key typed after that. A log that
  // drops its oldest input makes a hole in the seqs: the server then ends
  // each input stream with a protocol error.
  const full = new InputLog();
  const typed = InputLog.MAX_HELD + 900;
  let refused = 0;
  for (let i = 1; i <= typed; i++) {
    try {
      full.add(new TextEncoder().encode("k" + String(i).padStart(5, "0")));
    } catch (e) {
      if (!(e instanceof InputFull)) throw e;
      refused++;
    }
  }
  const kept = full.held.length;
  want(kept > 0 && kept < typed, "the log holds " + kept + " of " + typed + " inputs, so it has no limit to check");
  inp = await c.openInput("p2", { log: full });
  try {
    await inp.waitAcked(BigInt(kept), 20_000);
  } catch (e) {
    want(false, "the server ended the input stream of a full log: " + (e as Error).message + " (acked " + full.acked + " of " + kept + ")");
  }
  want(refused === typed - kept, "the log refused " + refused + " inputs, want " + (typed - kept));
  seq = inp.send("after the full log");
  want(seq === BigInt(kept + 1), "the input seq after the full log is " + seq + ", want " + (kept + 1));
  await inp.waitAcked(seq);
  ok("input log full", { typed, kept, refused, acked: Number(full.acked) });
  c.close();

  await refusals();
}

async function againstTuios(): Promise<void> {
  const c = await connect(target, { pin, signers: [loadKey(a.key!)] });
  note("connected", { session: c.sessionId, principal: c.principal, target_session: c.session });
  await nodeChecks(c);
  const sessions = await c.call("list-sessions");
  const names = (sessions.sessions ?? []).map((s: { name?: string }) => s.name);
  want(names.includes("work"), "list-sessions gave " + JSON.stringify(names));
  const windows = (await c.call("list-windows", { session: "work" })).windows ?? [];
  const labels = windows.map((w: Record<string, string>) => w.custom_name || w.name || w.title);
  want(labels.includes("ts"), "list-windows has no window ts: " + JSON.stringify(labels));
  ok("sessions", { sessions: names, windows: labels });

  const ps = await c.streamPane("ts");
  note("stream-pane", { info: ps.info });
  await ps.write("echo trp-ts-$((6*7))\r");
  const text = await ps.expect("trp-ts-42", 15_000);
  ok("stream-pane", { mode: ps.info.mode, seq: ps.seq, size: [ps.cols, ps.rows], tail: fromUTF8(text.slice(-200)) });
  ps.close();

  try {
    await c.call("list-windows", { session: "no-such-session" });
    throw new Check("a verb on a session that does not exist did not fail");
  } catch (e) {
    if (!(e instanceof VerbError)) throw e;
    want(e.code === "session_not_found", "the daemon error code is " + e.code);
    ok("daemon error", { code: e.code, message: e.message });
  }

  const es = await c.subscribe({ session: "work", types: ["window-created"] });
  const created = await c.call("new-window", { session: "work", name: "ts-events" });
  const ev = await es.next(15_000);
  want(ev !== undefined && ev.type === "window-created", "the first event is " + ev?.type);
  ok("events", { event: JSON.parse(fromUTF8(ev.json)), new_window: created });
  c.close();

  await refusals();
}

try {
  if (mode === "reference") await reference();
  else if (mode === "tuios") await againstTuios();
  else throw new Check("unknown mode " + mode);
} catch (e) {
  const err = e as Error;
  save(a.out!, err.name + ": " + err.message);
  console.log("FAIL: " + err.name + ": " + err.message);
  process.exit(1);
}
save(a.out!, null);
console.log("transcript: " + a.out);
process.exit(0);
