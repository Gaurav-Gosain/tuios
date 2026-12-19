// The TRP client: session setup, verbs, events and streams.
//
//   const c = await connect("tuios://host/work", { pin: "SHA256:..." });  // node.ts
//   const sessions = await c.call("list-sessions");
//
// Client.start runs the session on any carrier (Conn). See
// docs/protocol/TRP.md for the protocol.

import { FrameReader, Family, Type, encode as encodeFrame } from "./frame.ts";
import type { Frame } from "./frame.ts";
import { ConnectionClosed, PinMismatch } from "./carrier.ts";
import type { Conn, Stream } from "./carrier.ts";
import {
  Auth, AuthResult, Error as ErrorMsg, Event, Hello, PaneSeq, Ping, Pong, StreamOpen, Verb, VerbResult, Welcome,
} from "./messages.ts";
import { fingerprint, signProof } from "./sshsig.ts";
import type { Signer } from "./sshsig.ts";
import { concat, fromUTF8, sha256, utf8 } from "./bytes.ts";
import { Queue, TimeoutError, withTimeout } from "./queue.ts";
import { InputLog, InputStream, PaneOutput, PaneStream } from "./panes.ts";

export const VERSION = "0.1.0";
export const BUILD = "tuios-trp-typescript/" + VERSION;

export const PROTOCOL_VERSION = 1n;
export const EXPORTER_LABEL = "EXPORTER-tuios-auth";
export const EXPORTER_LEN = 32;
export const MAX_AUTH_TRIES = 8;
export const HEARTBEAT_INTERVAL_MS = 15_000;
export const HEARTBEAT_MISSES = 2;
export const CAP_STATE_SYNC = 1n;

export const CODE_OK = 0;
export const CODE_PROTOCOL = 1;
export const CODE_NOT_AUTHORIZED = 2;
export const CODE_TIMEOUT = 3;
export const CODE_NOT_ALLOWED = 4;

/** The DER SubjectPublicKeyInfo of an Ed25519 key is this prefix and the key. */
const ED25519_SPKI_PREFIX = new Uint8Array([0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00]);

/** The pin of a node id: the 32-byte Ed25519 key of a server. */
export function pinOfNode(node: Uint8Array): Promise<Uint8Array> {
  return sha256(concat(ED25519_SPKI_PREFIX, node));
}

/**
 * Check Welcome.node against the pin that the carrier checked (section 5.2
 * of the spec). Returns the node id, or an empty array when the server sent
 * none. Throws ProtocolError for a node id that is not 32 bytes and
 * PinMismatch for one that gives another pin.
 */
export async function checkNode(node: Uint8Array, pin: Uint8Array): Promise<Uint8Array> {
  if (node.length === 0) return node;
  if (node.length !== 32) throw new ProtocolError("the server sent a node id that is not 32 bytes");
  const got = await pinOfNode(node);
  if (got.length !== pin.length || got.some((b, i) => b !== pin[i])) {
    throw new PinMismatch("the node id in Welcome does not match the server key");
  }
  return node;
}

/** The server broke the session protocol. */
export class ProtocolError extends ConnectionClosed {
  constructor(message: string) {
    super(message, CODE_PROTOCOL);
    this.name = "ProtocolError";
  }
}

/** The server accepted none of the keys. */
export class NotAuthorized extends Error {
  constructor(message: string) {
    super(message);
    this.name = "NotAuthorized";
  }
}

/** A verb failed. message is the error text, result the error object of the daemon when it sent one. */
export class VerbError extends Error {
  verb: string;
  result: unknown;

  constructor(verb: string, message: string, result?: unknown) {
    super(message);
    this.name = "VerbError";
    this.verb = verb;
    this.result = result;
  }

  /** The error code of the daemon, such as session_not_found. */
  get code(): string | undefined {
    const r = this.result;
    if (typeof r === "object" && r !== null && typeof (r as Record<string, unknown>).code === "string") {
      return (r as Record<string, unknown>).code as string;
    }
    return undefined;
  }
}

/** Options of a session. */
export interface SessionOptions {
  /** The keys to prove, in order. The server accepts at most 8 tries. */
  signers: Signer[];
  /** The session part of the target, such as work in tuios://host/work. */
  session?: string;
  /**
   * The 32-byte pin that the carrier checked. With it, the client refuses a
   * Welcome whose node id gives another pin. Without it, the client takes no
   * node id.
   */
  pin?: Uint8Array;
  build?: string;
  caps?: bigint;
  /** The resume token of an earlier Welcome, for a resume (section 7.2). */
  resumeToken?: Uint8Array;
  /** The output offset this client holds per pane, for a resume. */
  panes?: [string, bigint][];
  /** Give up on the session setup after this many milliseconds. Default 60 s. */
  timeoutMs?: number;
  /** The interval of the heartbeat. Default 15 s. */
  heartbeatMs?: number;
  /**
   * The 32-byte value the key proof signs, when the carrier has no TLS
   * exporter. Called with the first frame from the server, which must be
   * the challenge of that carrier. A browser carrier sets it.
   */
  binding?: (first: Frame) => Promise<Uint8Array>;
}

/** The events of one subscribe call, in order. */
export class EventStream implements AsyncIterable<Event> {
  /** The result of the subscribe verb. */
  result: unknown;
  private q: Queue<Event>;

  constructor(q: Queue<Event>, result: unknown) {
    this.q = q;
    this.result = result;
  }

  /** The next event, or undefined when the stream ended. */
  next(timeoutMs?: number): Promise<Event | undefined> {
    return this.q.next(timeoutMs);
  }

  async *[Symbol.asyncIterator](): AsyncIterator<Event> {
    for (;;) {
      const ev = await this.q.next();
      if (ev === undefined) return;
      yield ev;
    }
  }
}

interface Pending {
  name: string;
  resolve: (r: VerbResult) => void;
  reject: (e: Error) => void;
}

function verbValue(name: string, res: VerbResult): unknown {
  const result = res.result.length > 0 ? JSON.parse(fromUTF8(res.result)) : null;
  if (res.error) throw new VerbError(name, res.error, result);
  return result;
}

/** A TRP session with a tuios server. */
export class Client {
  readonly conn: Conn;
  session = "";
  sessionId: Uint8Array = new Uint8Array(0);
  resumeToken: Uint8Array = new Uint8Array(0);
  resumed = false;
  caps = 0n;
  principal = "";
  /** The server's node id from Welcome, checked against the pin. Empty when the server sent none. */
  node: Uint8Array = new Uint8Array(0);
  keyFingerprint = "";
  /** The round trip of the last heartbeat, in milliseconds. */
  rttMs: number | undefined;

  private ctl!: Stream;
  private ctlReader!: FrameReader;
  private nextID = 1n;
  private pending = new Map<bigint, Pending>();
  private events = new Map<bigint, Queue<Event>>();
  private eventStreams = new Map<bigint, Stream>();
  private paneOutputs = new Queue<PaneOutput>();
  private lastRecv = Date.now();
  private pingSeq = 0n;
  private pings = new Map<bigint, { resolve: (ms: number) => void; reject: (e: Error) => void }>();
  private beat: ReturnType<typeof setInterval> | undefined;
  private closeError: Error | undefined;
  private closedResolve!: () => void;
  private closedPromise: Promise<void>;

  private constructor(conn: Conn) {
    this.conn = conn;
    this.closedPromise = new Promise((r) => (this.closedResolve = r));
  }

  /** Run the session setup on conn: Hello, Auth with each signer, Welcome. */
  static async start(conn: Conn, opts: SessionOptions): Promise<Client> {
    if (opts.signers.length === 0) throw new NotAuthorized("no SSH key to prove: start ssh-agent or give a key");
    const c = new Client(conn);
    c.session = opts.session ?? "";
    try {
      await withTimeout(c.handshake(opts), opts.timeoutMs ?? 60_000, "the session setup");
    } catch (e) {
      conn.close(CODE_OK, "");
      throw e;
    }
    void c.readControl();
    void c.acceptStreams();
    void conn.closed.then((info) => {
      const err = info.code !== undefined && info.remote
        ? new ConnectionClosed(`the server closed the connection (code ${info.code})${info.reason ? ": " + info.reason : ""}`, info.code, info.reason)
        : new ConnectionClosed(info.reason || "the connection to the server ended");
      c.fail(err);
    });
    const interval = opts.heartbeatMs ?? HEARTBEAT_INTERVAL_MS;
    c.beat = setInterval(() => c.heartbeat(interval), interval);
    (c.beat as { unref?: () => void }).unref?.();
    return c;
  }

  private async handshake(opts: SessionOptions): Promise<void> {
    this.ctl = await this.conn.openStream();
    this.ctlReader = new FrameReader(this.ctl);
    const hello = Hello.create({
      version: PROTOCOL_VERSION,
      caps: opts.caps ?? 0n,
      resumeToken: opts.resumeToken ?? new Uint8Array(0),
      panes: (opts.panes ?? []).map(([pane, seq]) => PaneSeq.create({ pane, seq })),
      build: opts.build ?? BUILD,
    });
    const first = encodeFrame(Type.STREAM_OPEN, StreamOpen.encode(StreamOpen.create({ family: Family.CONTROL })));
    const second = encodeFrame(Type.HELLO, Hello.encode(hello));
    const both = new Uint8Array(first.length + second.length);
    both.set(first);
    both.set(second, first.length);
    await this.ctl.write(both);

    let msg = this.conn.exportKeyingMaterial(EXPORTER_LABEL, EXPORTER_LEN);
    if (msg === undefined) {
      if (!opts.binding) throw new ProtocolError("the carrier has no TLS exporter and no other binding");
      msg = await opts.binding(await this.nextControlFrame());
    }
    let tries = 0;
    const refusals: string[] = [];
    for (const signer of opts.signers) {
      if (tries >= MAX_AUTH_TRIES) break;
      tries++;
      const proof = await signProof(signer, msg);
      await this.ctl.write(encodeFrame(Type.AUTH, Auth.encode(Auth.create({ sig: proof }))));
      for (;;) {
        const f = await this.nextControlFrame();
        if (f.type === Type.VERB_RESULT) continue;
        if (f.type === Type.AUTH_RESULT) {
          refusals.push(AuthResult.decode(f.body).message);
          break;
        }
        if (f.type === Type.WELCOME) {
          const wel = Welcome.decode(f.body);
          if (wel.sessionId.length !== 16) throw new ProtocolError("the server sent a session id that is not 16 bytes");
          if (opts.pin) {
            try {
              this.node = await checkNode(wel.node, opts.pin);
            } catch (e) {
              this.conn.close(CODE_PROTOCOL, (e as Error).message);
              throw e;
            }
          }
          this.sessionId = wel.sessionId;
          this.resumeToken = wel.resumeToken;
          this.resumed = wel.resumed;
          this.caps = wel.caps;
          this.principal = wel.principal;
          this.keyFingerprint = await fingerprint(signer.publicBlob);
          return;
        }
        throw new ProtocolError(`the server sent frame type ${f.type} during the handshake`);
      }
    }
    const why = refusals.length > 0 ? refusals[refusals.length - 1] : "no key was tried";
    throw new NotAuthorized(`the server accepted none of the keys: ${why}`);
  }

  private async nextControlFrame(): Promise<Frame> {
    let f: Frame | null;
    try {
      f = await this.ctlReader.read();
    } catch (e) {
      if (e instanceof ConnectionClosed) throw e;
      f = null;
    }
    if (f === null) {
      const info = await Promise.race([this.conn.closed, new Promise<undefined>((r) => setTimeout(() => r(undefined), 50))]);
      if (info?.code !== undefined) {
        throw new ConnectionClosed(`the server closed the connection (code ${info.code})${info.reason ? ": " + info.reason : ""}`, info.code, info.reason);
      }
      throw new ConnectionClosed("the connection to the server ended");
    }
    this.lastRecv = Date.now();
    return f;
  }

  private async readControl(): Promise<void> {
    try {
      for (;;) {
        const f = await this.nextControlFrame();
        switch (f.type) {
          case Type.PING:
            // The Pong body is the Ping body, unchanged (section 10).
            await this.send(Type.PONG, f.body);
            break;
          case Type.PONG: {
            const p = Pong.decode(f.body);
            const ms = Number(BigInt(Date.now()) * 1_000_000n - p.time) / 1e6;
            if (p.seq === this.pingSeq) this.rttMs = ms;
            const w = this.pings.get(p.seq);
            if (w) {
              this.pings.delete(p.seq);
              w.resolve(ms);
            }
            break;
          }
          case Type.VERB_RESULT: {
            const res = VerbResult.decode(f.body);
            const p = this.pending.get(res.id);
            if (p) {
              this.pending.delete(res.id);
              p.resolve(res);
            }
            break;
          }
          case Type.ERROR: {
            const e = ErrorMsg.decode(f.body);
            throw new ConnectionClosed(`the server ended the session: ${e.message}`, e.code, e.message);
          }
        }
      }
    } catch (e) {
      this.fail(e as Error);
    }
  }

  private heartbeat(interval: number): void {
    if (this.closed) return;
    if (Date.now() - this.lastRecv > HEARTBEAT_MISSES * interval) {
      this.fail(new ConnectionClosed("the server stopped answering"));
      this.conn.close(CODE_TIMEOUT, "the server stopped answering");
      return;
    }
    this.pingSeq++;
    void this.send(Type.PING, Ping.encode(Ping.create({ seq: this.pingSeq, time: BigInt(Date.now()) * 1_000_000n }))).catch(() => {});
  }

  /** Ping the server on the control stream. Resolves with the round trip in milliseconds. */
  async ping(timeoutMs = 10_000): Promise<number> {
    this.pingSeq++;
    const seq = this.pingSeq;
    const p = new Promise<number>((resolve, reject) => this.pings.set(seq, { resolve, reject }));
    try {
      await this.send(Type.PING, Ping.encode(Ping.create({ seq, time: BigInt(Date.now()) * 1_000_000n })));
      return await withTimeout(p, timeoutMs, "the ping");
    } finally {
      this.pings.delete(seq);
    }
  }

  private fail(err: Error): void {
    if (this.closeError) return;
    if (!(err instanceof ConnectionClosed)) err = new ProtocolError(err.message);
    this.closeError = err;
    if (this.beat !== undefined) clearInterval(this.beat);
    for (const p of this.pending.values()) p.reject(err);
    this.pending.clear();
    for (const p of this.pings.values()) p.reject(err);
    this.pings.clear();
    for (const q of this.events.values()) q.end();
    this.paneOutputs.end();
    this.closedResolve();
  }

  private async send(type: number, body: Uint8Array): Promise<void> {
    if (this.closeError) throw this.closeError;
    await this.ctl.write(encodeFrame(type, body));
  }

  get closed(): boolean {
    return this.closeError !== undefined;
  }

  /** Wait until the session ends. Resolves with why. */
  async waitClosed(): Promise<Error | undefined> {
    await this.closedPromise;
    return this.closeError;
  }

  /** End the session and close the connection. */
  close(): void {
    if (!this.closeError) {
      this.conn.close(CODE_OK, "");
      this.fail(new ConnectionClosed("the client closed the connection"));
    }
  }

  /** Send one verb and return its raw VerbResult. */
  async verb(name: string, params?: Record<string, unknown>, timeoutMs: number | undefined = 60_000): Promise<VerbResult> {
    const id = this.nextID++;
    const p = new Promise<VerbResult>((resolve, reject) => this.pending.set(id, { name, resolve, reject }));
    const body = params ? utf8(JSON.stringify(params)) : new Uint8Array(0);
    try {
      await this.send(Type.VERB, Verb.encode(Verb.create({ id, name, params: body })));
      return await withTimeout(p, timeoutMs, `the verb ${name}`);
    } finally {
      this.pending.delete(id);
    }
  }

  /** Send one verb and return its result as JSON. Throws VerbError when the verb fails. */
  async call(name: string, params?: Record<string, unknown>, timeoutMs?: number): Promise<any> {
    return verbValue(name, await this.verb(name, params, timeoutMs));
  }

  /** Subscribe to events, with the params of the subscribe verb. */
  async subscribe(params?: Record<string, unknown>, timeoutMs?: number): Promise<EventStream> {
    const id = this.nextID++;
    const q = this.eventsQueue(id);
    const p = new Promise<VerbResult>((resolve, reject) => this.pending.set(id, { name: "subscribe", resolve, reject }));
    const body = params ? utf8(JSON.stringify(params)) : new Uint8Array(0);
    let res: VerbResult;
    try {
      await this.send(Type.VERB, Verb.encode(Verb.create({ id, name: "subscribe", params: body })));
      res = await withTimeout(p, timeoutMs ?? 60_000, "the verb subscribe");
    } catch (e) {
      this.dropEvents(id);
      throw e;
    } finally {
      this.pending.delete(id);
    }
    try {
      return new EventStream(q, verbValue("subscribe", res));
    } catch (e) {
      this.dropEvents(id);
      throw e;
    }
  }

  private eventsQueue(id: bigint): Queue<Event> {
    const q = new Queue<Event>();
    this.events.set(id, q);
    return q;
  }

  // A failed subscribe ends its events stream. A stream that comes later
  // finds no queue and acceptStream aborts it.
  private dropEvents(id: bigint): void {
    this.events.delete(id);
    this.eventStreams.get(id)?.abort();
    this.eventStreams.delete(id);
  }

  private async acceptStreams(): Promise<void> {
    for (;;) {
      const st = await this.conn.acceptStream();
      if (st === null) return;
      void this.acceptStream(st);
    }
  }

  private async acceptStream(st: Stream): Promise<void> {
    const r = new FrameReader(st);
    let op: StreamOpen;
    try {
      const f = await withTimeout(r.read(), 10_000, "the StreamOpen frame");
      if (f === null || f.type !== Type.STREAM_OPEN || f.body.length > 256) {
        st.abort();
        return;
      }
      op = StreamOpen.decode(f.body);
    } catch {
      st.abort();
      return;
    }
    if (op.family === Family.EVENTS) {
      const id = op.transfer;
      const q = this.events.get(id);
      if (!q || this.eventStreams.has(id)) {
        st.abort();
        return;
      }
      this.eventStreams.set(id, st);
      try {
        for (;;) {
          const f = await r.read();
          if (f === null) break;
          if (f.type === Type.EVENT) q.push(Event.decode(f.body));
        }
      } catch {
        // The stream ended early: the queue ends below.
      }
      q.end();
      if (this.eventStreams.get(id) === st) {
        this.eventStreams.delete(id);
        this.events.delete(id);
      }
    } else if (op.family === Family.PANE_OUTPUT) {
      try {
        this.paneOutputs.push(await PaneOutput.open(op, st, r));
      } catch {
        st.abort();
      }
    } else {
      // Spec 4.1: Error with code PROTOCOL, then close both sides. close()
      // drops the unread bytes and gives them back to the connection window.
      const e = ErrorMsg.create({ code: CODE_PROTOCOL, message: "the client does not take this stream" });
      await st.write(encodeFrame(Type.ERROR, ErrorMsg.encode(e))).catch(() => {});
      st.close();
    }
  }

  /** Open a stream and send its StreamOpen frame. */
  async openStream(open: StreamOpen): Promise<Stream> {
    if (this.closeError) throw this.closeError;
    const st = await this.conn.openStream();
    await st.write(encodeFrame(Type.STREAM_OPEN, StreamOpen.encode(open)));
    return st;
  }

  /** Open a daemon stream: one connection to the local socket of the daemon, both ways. */
  openDaemon(): Promise<Stream> {
    return this.openStream(StreamOpen.create({ family: Family.DAEMON }));
  }

  /**
   * Stream one pane with the stream-pane verb, on a daemon stream. The
   * PaneStream gives the output of the pane and takes input for it.
   */
  async streamPane(window: string, params: Record<string, unknown> = {}): Promise<PaneStream> {
    const p: Record<string, unknown> = { window };
    if (this.session) p.session = this.session;
    Object.assign(p, params);
    return PaneStream.start(await this.openDaemon(), p);
  }

  /** Wait for the next pane-output stream the server opens (section 7.1). */
  async nextPaneOutput(timeoutMs?: number): Promise<PaneOutput> {
    const po = await this.paneOutputs.next(timeoutMs);
    if (po === undefined) throw this.closeError ?? new ConnectionClosed("the connection is closed");
    return po;
  }

  /** Open an input stream for pane (section 7.4). Inputs that log holds unacknowledged go first. */
  async openInput(pane: string, opts: { attach?: bigint; log?: InputLog } = {}): Promise<InputStream> {
    const st = await this.openStream(StreamOpen.create({ family: Family.INPUT, pane, transfer: opts.attach ?? 0n }));
    const log = opts.log ?? new InputLog();
    log.bind(this.sessionId);
    return new InputStream(st, log);
  }
}

export { TimeoutError };
