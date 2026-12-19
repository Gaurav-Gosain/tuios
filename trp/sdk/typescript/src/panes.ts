// Pane output and input.
//
// Two ways reach a pane:
//
// - PaneStream runs the stream-pane verb of the daemon on a TRP daemon
//   stream. It carries the output of one pane and takes input for it. This is
//   the way that works with tuios version 1, for any pane.
// - PaneOutput and InputStream are the pane-output and input streams of TRP
//   (sections 7.1 and 7.4 of the spec). tuios opens pane-output streams
//   inside the attach of a full client, so an SDK sees them only from a server
//   that opens them on its own.

import { FrameReader, Type, encode as encodeFrame } from "./frame.ts";
import type { Stream } from "./carrier.ts";
import { Input, InputAck, PaneOutputHeader } from "./messages.ts";
import type { StreamOpen } from "./messages.ts";
import { concat, fromUTF8, utf8 } from "./bytes.ts";
import { withTimeout } from "./queue.ts";

const MAX_STREAM_FRAME = 16 << 20;
export const MAX_INPUT = 64 << 10;

/** The whole pane: bytes that paint it on a fresh terminal of cols by rows. */
export interface Snapshot { kind: "snapshot"; seq: bigint; cols: number; rows: number; data: Uint8Array }
/** Output of the pane. seq is the offset after the last byte of data. */
export interface Output { kind: "output"; seq: bigint; data: Uint8Array }
export interface Resize { kind: "resize"; seq: bigint; cols: number; rows: number }
/** The daemon refused a frame, or a lease ended. The stream goes on. */
export interface StreamError { kind: "error"; code: string; message: string }
/** The id of the first history row of the next Snapshot. */
export interface History { kind: "history"; rowId: bigint }
/** The stream ended: the program exited, the window closed, or the read was refused. */
export interface Exit { kind: "exit"; reason: string }
export interface Unknown { kind: "unknown"; type: number; payload: Uint8Array }

export type PaneFrame = Snapshot | Output | Resize | StreamError | History | Exit | Unknown;

/** The daemon refused the stream-pane verb. */
export class StreamRefused extends Error {
  error: unknown;

  constructor(message: string, error?: unknown) {
    super(message);
    this.name = "StreamRefused";
    this.error = error;
  }
}

function parsePaneFrame(t: number, p: Uint8Array): PaneFrame {
  const dv = new DataView(p.buffer, p.byteOffset, p.byteLength);
  const need = (n: number) => {
    if (p.length < n) throw new Error(`stream-pane frame ${String.fromCharCode(t)} is too short`);
  };
  switch (String.fromCharCode(t)) {
    case "S":
      need(12);
      return { kind: "snapshot", seq: dv.getBigUint64(0), cols: dv.getUint16(8), rows: dv.getUint16(10), data: p.slice(12) };
    case "O":
      need(8);
      return { kind: "output", seq: dv.getBigUint64(0), data: p.slice(8) };
    case "R":
      need(12);
      return { kind: "resize", seq: dv.getBigUint64(0), cols: dv.getUint16(8), rows: dv.getUint16(10) };
    case "H":
      need(8);
      return { kind: "history", rowId: dv.getBigUint64(0) };
    case "E": {
      let v: Record<string, unknown> = {};
      try {
        v = JSON.parse(fromUTF8(p)) as Record<string, unknown>;
      } catch {
        v = {};
      }
      return { kind: "error", code: String(v.code ?? ""), message: String(v.message ?? fromUTF8(p)) };
    }
    case "X":
      return { kind: "exit", reason: fromUTF8(p) };
    default:
      return { kind: "unknown", type: t, payload: p };
  }
}

function indexOf(hay: Uint8Array, needle: Uint8Array): number {
  outer: for (let i = 0; i + needle.length <= hay.length; i++) {
    for (let j = 0; j < needle.length; j++) if (hay[i + j] !== needle[j]) continue outer;
    return i;
  }
  return -1;
}

/** One pane streamed with the stream-pane verb. */
export class PaneStream implements AsyncIterable<PaneFrame> {
  info: Record<string, unknown>;
  window: string;
  seq: bigint;
  cols: number;
  rows: number;
  exit: Exit | undefined;
  private st: Stream;
  private r: FrameReader;
  private textBuf: Uint8Array = new Uint8Array(0);

  private constructor(st: Stream, r: FrameReader, info: Record<string, unknown>) {
    this.st = st;
    this.r = r;
    this.info = info;
    this.window = String(info.window ?? "");
    this.seq = BigInt(Number(info.seq ?? 0));
    this.cols = Number(info.cols ?? 0);
    this.rows = Number(info.rows ?? 0);
  }

  /** Send the stream-pane verb on st, a daemon stream, and read its reply. */
  static async start(st: Stream, params: Record<string, unknown>): Promise<PaneStream> {
    const r = new FrameReader(st);
    await st.write(utf8(JSON.stringify({ id: 1, verb: "stream-pane", params }) + "\n"));
    const line = await r.readLine();
    if (line === null) throw new StreamRefused("the daemon stream ended before the stream-pane reply");
    const reply = JSON.parse(fromUTF8(line)) as Record<string, unknown>;
    const err = reply.error;
    if (err) {
      const msg = typeof err === "object" && err !== null ? String((err as Record<string, unknown>).message ?? "stream-pane failed") : String(err);
      st.abort();
      throw new StreamRefused(msg, err);
    }
    return new PaneStream(st, r, (reply.result as Record<string, unknown>) ?? {});
  }

  /** Read the next frame. Returns undefined at the end of the stream. */
  async next(timeoutMs?: number): Promise<PaneFrame | undefined> {
    return withTimeout(this.read(), timeoutMs, "the next stream-pane frame");
  }

  private async read(): Promise<PaneFrame | undefined> {
    if (this.exit) return undefined;
    const head = await this.r.readExactly(5);
    if (head === null) return undefined;
    const n = new DataView(head.buffer, head.byteOffset, 5).getUint32(1);
    if (n > MAX_STREAM_FRAME) throw new Error(`a stream-pane frame of ${n} bytes is too long`);
    const payload = n === 0 ? new Uint8Array(0) : await this.r.readExactly(n);
    if (payload === null) return undefined;
    const f = parsePaneFrame(head[0]!, payload);
    switch (f.kind) {
      case "snapshot":
        this.seq = f.seq;
        this.cols = f.cols;
        this.rows = f.rows;
        this.textBuf = f.data;
        break;
      case "output":
        this.seq = f.seq;
        this.textBuf = concat(this.textBuf, f.data);
        break;
      case "resize":
        this.seq = f.seq;
        this.cols = f.cols;
        this.rows = f.rows;
        break;
      case "exit":
        this.exit = f;
        break;
    }
    return f;
  }

  async *[Symbol.asyncIterator](): AsyncIterator<PaneFrame> {
    for (;;) {
      const f = await this.read();
      if (f === undefined) return;
      yield f;
    }
  }

  /** The bytes read since the last Snapshot, the Snapshot included. */
  get text(): Uint8Array {
    return this.textBuf;
  }

  /** Read until the bytes since the last Snapshot hold needle. Returns those bytes. */
  async expect(needle: string | Uint8Array, timeoutMs = 10_000): Promise<Uint8Array> {
    const n = typeof needle === "string" ? utf8(needle) : needle;
    const run = async () => {
      while (indexOf(this.textBuf, n) < 0) {
        if ((await this.read()) === undefined) throw new Error(`the pane stream ended before ${JSON.stringify(fromUTF8(n))} appeared`);
      }
      return this.textBuf;
    };
    return withTimeout(run(), timeoutMs, "the expected output");
  }

  private async frame(t: string, payload: Uint8Array): Promise<void> {
    const h = new Uint8Array(5);
    h[0] = t.charCodeAt(0);
    new DataView(h.buffer).setUint32(1, payload.length);
    await this.st.write(concat(h, payload));
  }

  /** Type data into the pane. Longer data goes in more than one frame. */
  async write(data: string | Uint8Array): Promise<void> {
    const b = typeof data === "string" ? utf8(data) : data;
    for (let i = 0; i < b.length; i += MAX_INPUT) await this.frame("I", b.subarray(i, i + MAX_INPUT));
  }

  /** Hold the pane at most cols by rows. Send it again every 10 seconds. 0, 0 ends the lease. */
  async lease(cols: number, rows: number): Promise<void> {
    const p = new Uint8Array(4);
    new DataView(p.buffer).setUint16(0, cols);
    new DataView(p.buffer).setUint16(2, rows);
    await this.frame("L", p);
  }

  /** Say if the pane is on the screen: 0 hidden, 1 shown, 2 shown with the focus. */
  async shown(state: number): Promise<void> {
    await this.frame("F", new Uint8Array([state]));
  }

  close(): void {
    this.st.abort();
  }
}

/** A pane-output stream of TRP (section 7.1). seq is the offset after the last byte read. */
export class PaneOutput implements AsyncIterable<Uint8Array> {
  pane: string;
  seq: bigint;
  gap: boolean;
  replay: Uint8Array;
  /** The attach id of the stream, from its StreamOpen. */
  attach: bigint;
  private st: Stream;
  private r: FrameReader;

  private constructor(h: PaneOutputHeader, attach: bigint, st: Stream, r: FrameReader) {
    this.pane = h.pane;
    this.seq = h.seq;
    this.gap = h.gap;
    this.replay = h.replay;
    this.attach = attach;
    this.st = st;
    this.r = r;
  }

  static async open(op: StreamOpen, st: Stream, r: FrameReader): Promise<PaneOutput> {
    const f = await r.read();
    if (f === null || f.type !== Type.PANE_OUTPUT_HEADER) throw new Error("a pane-output stream does not start with PaneOutputHeader");
    return new PaneOutput(PaneOutputHeader.decode(f.body), op.transfer, st, r);
  }

  /** The next output bytes, or null at the end of the stream. */
  async read(timeoutMs?: number): Promise<Uint8Array | null> {
    const run = async (): Promise<Uint8Array | null> => {
      for (;;) {
        let f;
        try {
          f = await this.r.read();
        } catch {
          return null;
        }
        if (f === null) return null;
        if (f.type !== Type.PANE_OUTPUT) continue;
        this.seq += BigInt(f.body.length);
        return f.body;
      }
    };
    return withTimeout(run(), timeoutMs, "the next pane output");
  }

  async *[Symbol.asyncIterator](): AsyncIterator<Uint8Array> {
    for (;;) {
      const b = await this.read();
      if (b === null) return;
      yield b;
    }
  }

  close(): void {
    this.st.abort();
  }
}

/**
 * The log did not take an input: too much input waits for the server. The
 * input has no seq and was not sent. Drop it, or try again after an ack.
 */
export class InputFull extends Error {
  constructor() {
    super("too much input waits for the server");
    this.name = "InputFull";
  }
}

/**
 * The input of one pane: each Input is kept until the server acknowledges it (section 7.4).
 * A full log refuses new input and keeps the old: the seqs of the held inputs
 * have no hole, and a server ends a stream whose seq skips ahead.
 */
export class InputLog {
  static MAX_HELD = 4096;
  static MAX_HELD_BYTES = 4 << 20;
  nextSeq = 1n;
  acked = 0n;
  held: Input[] = [];
  /** The session the seqs count in. Seqs start at 1 in each session (section 7.4). */
  session: Uint8Array | undefined;
  private bytes = 0;
  private waiters: (() => void)[] = [];

  /** Number data and keep it. Throws InputFull, and takes nothing, when the log is full. */
  add(data: Uint8Array): Input {
    const n = this.held.length;
    if (n >= InputLog.MAX_HELD || (n > 0 && this.bytes + data.length > InputLog.MAX_HELD_BYTES)) throw new InputFull();
    const inp = Input.create({ seq: this.nextSeq, data: data.slice() });
    this.nextSeq++;
    this.held.push(inp);
    this.bytes += data.length;
    return inp;
  }

  /**
   * Tie the log to a session. When the session is another one (the server
   * did not resume it), the held inputs are numbered again from 1.
   */
  bind(session: Uint8Array): void {
    const old = this.session;
    this.session = session.slice();
    if (old === undefined || (old.length === session.length && old.every((b, i) => b === session[i]))) return;
    this.held.forEach((inp, i) => (inp.seq = BigInt(i + 1)));
    this.acked = 0n;
    this.nextSeq = BigInt(this.held.length + 1);
  }

  ack(seq: bigint): void {
    if (seq <= this.acked) return;
    this.acked = seq;
    let n = 0;
    while (n < this.held.length && this.held[n]!.seq <= seq) this.bytes -= this.held[n++]!.data.length;
    if (n > 0) this.held.splice(0, n);
    this.changed();
  }

  /** Resolves on the next ack or when the stream ends. */
  waitChange(): Promise<void> {
    return new Promise((r) => this.waiters.push(r));
  }

  changed(): void {
    for (const w of this.waiters.splice(0)) w();
  }
}

/** An input stream of TRP: Input frames out, InputAck frames back. */
export class InputStream {
  log: InputLog;
  /** Resolves when the server ends the stream. */
  readonly done: Promise<void>;
  private st: Stream;
  private ended = false;
  private sending: Promise<void> = Promise.resolve();

  constructor(st: Stream, log: InputLog) {
    this.st = st;
    this.log = log;
    for (const inp of log.held) this.queue(encodeFrame(Type.INPUT, Input.encode(inp)));
    this.done = this.readAcks();
  }

  private queue(b: Uint8Array): void {
    this.sending = this.sending.then(() => this.st.write(b)).catch(() => {});
  }

  private async readAcks(): Promise<void> {
    const r = new FrameReader(this.st);
    try {
      for (;;) {
        const f = await r.read();
        if (f === null) break;
        if (f.type === Type.INPUT_ACK) this.log.ack(InputAck.decode(f.body).seq);
      }
    } catch {
      // The stream ended: the caller sees it in done and in send.
    }
    this.ended = true;
    this.log.changed();
  }

  /** Send data to the pane. Returns the seq of the Input. Throws InputFull when the log is full: the stream stays good. */
  send(data: string | Uint8Array): bigint {
    const b = typeof data === "string" ? utf8(data) : data;
    if (b.length > MAX_INPUT) throw new Error("an Input holds at most 64 KiB");
    const inp = this.log.add(b);
    if (this.ended) throw new Error("the input stream ended; open a new one to send the held input");
    this.queue(encodeFrame(Type.INPUT, Input.encode(inp)));
    return inp.seq;
  }

  /** Wait until the server acknowledged every Input up to seq. */
  async waitAcked(seq: bigint, timeoutMs = 10_000): Promise<void> {
    const run = async () => {
      while (this.log.acked < seq) {
        if (this.ended) throw new Error("the input stream ended before the ack");
        await this.log.waitChange();
      }
    };
    return withTimeout(run(), timeoutMs, "the input ack");
  }

  close(): void {
    void this.sending.then(() => this.st.closeWrite()).catch(() => {});
  }
}
