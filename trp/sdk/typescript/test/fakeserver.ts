// A scripted TRP server for the session tests: TLS 1.3, the TCP carrier
// records of section 2.3, and TRP frames on top. It runs no session logic of
// its own. Each test reads what the client sent and writes what it wants.

import { createServer } from "node:tls";
import type { Server, TLSSocket } from "node:tls";
import { execFileSync } from "node:child_process";
import { createHash, createPublicKey } from "node:crypto";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { Family, Type, encode as encodeFrame, parse, FrameTruncated } from "../src/frame.ts";
import type { Frame } from "../src/frame.ts";
import { messages, parseKey } from "../src/node.ts";
import type { Client, KeySigner } from "../src/node.ts";
import { connect, pinText } from "../src/node.ts";

export const OPEN = 1, DATA = 2, FIN = 3, RESET = 4, WINDOW = 5, CLOSE = 7, STOP = 8, PING = 9, PONG = 10;
export const STREAM_WINDOW = 1 << 20;

export interface Rec {
  type: number;
  id: number;
  payload: Uint8Array;
}

function u64(n: number | bigint): Buffer {
  const b = Buffer.allocUnsafe(8);
  b.writeBigUInt64BE(BigInt(n));
  return b;
}

/** One stream as the server sees it. */
export class ServerStream {
  readonly id: number;
  private peer: Peer;
  private buf: Uint8Array = new Uint8Array(0);
  frames: Frame[] = [];
  fin = false;
  reset = false;
  stopped = false;
  private waiters: (() => void)[] = [];

  constructor(peer: Peer, id: number) {
    this.peer = peer;
    this.id = id;
  }

  push(p: Uint8Array): void {
    const b = new Uint8Array(this.buf.length + p.length);
    b.set(this.buf);
    b.set(p, this.buf.length);
    this.buf = b;
    for (;;) {
      try {
        const [f, rest] = parse(this.buf);
        this.buf = rest;
        this.frames.push(f);
      } catch (e) {
        if (e instanceof FrameTruncated) break;
        throw e;
      }
    }
    this.wake();
  }

  wake(): void {
    for (const w of this.waiters.splice(0)) w();
  }

  /** Wait for a frame of type, take it and return it. */
  async frame(type: number, ms = 5000): Promise<Frame> {
    return this.until(() => {
      const i = this.frames.findIndex((f) => f.type === type);
      return i < 0 ? undefined : this.frames.splice(i, 1)[0];
    }, ms, "frame type " + type + " on stream " + this.id);
  }

  async until<T>(pick: () => T | undefined, ms: number, what: string): Promise<T> {
    const end = Date.now() + ms;
    for (;;) {
      const v = pick();
      if (v !== undefined) return v;
      const left = end - Date.now();
      if (left <= 0) throw new Error("timed out waiting for " + what);
      await new Promise<void>((r) => {
        const t = setTimeout(r, left);
        this.waiters.push(() => {
          clearTimeout(t);
          r();
        });
      });
    }
  }

  write(type: number, body: Uint8Array): void {
    this.peer.rec(DATA, this.id, encodeFrame(type, body));
  }

  writeRaw(b: Uint8Array): void {
    this.peer.rec(DATA, this.id, b);
  }

  end(): void {
    this.peer.rec(FIN, this.id);
  }
}

/** The server side of one carrier connection. */
export class Peer {
  readonly sock: TLSSocket;
  streams = new Map<number, ServerStream>();
  recs: Rec[] = [];
  private inbuf: Buffer = Buffer.alloc(0);
  private nextID = 2;
  private opened: ServerStream[] = [];
  private waiters: (() => void)[] = [];

  constructor(sock: TLSSocket) {
    this.sock = sock;
    sock.on("data", (d: Buffer) => this.onData(d));
    sock.on("error", () => {});
  }

  rec(type: number, id: number, payload: Uint8Array = new Uint8Array(0)): void {
    for (let off = 64 << 10; type === DATA && payload.length > off; ) {
      this.rec(DATA, id, payload.subarray(0, off));
      payload = payload.subarray(off);
    }
    const h = Buffer.allocUnsafe(9);
    h[0] = type;
    h.writeUInt32BE(id, 1);
    h.writeUInt32BE(payload.length, 5);
    this.sock.write(Buffer.concat([h, payload]));
  }

  private onData(d: Buffer): void {
    this.inbuf = Buffer.concat([this.inbuf, d]);
    while (this.inbuf.length >= 9) {
      const type = this.inbuf[0]!;
      const id = this.inbuf.readUInt32BE(1);
      const n = this.inbuf.readUInt32BE(5);
      if (this.inbuf.length < 9 + n) break;
      const payload = new Uint8Array(this.inbuf.subarray(9, 9 + n));
      this.inbuf = this.inbuf.subarray(9 + n);
      this.handle({ type, id, payload });
    }
  }

  private handle(r: Rec): void {
    this.recs.push(r);
    if (r.type === PING) this.rec(PONG, 0, r.payload);
    let s = this.streams.get(r.id);
    if (r.type === OPEN) {
      s = new ServerStream(this, r.id);
      this.streams.set(r.id, s);
      this.opened.push(s);
    } else if (s) {
      if (r.type === DATA) s.push(r.payload);
      if (r.type === FIN) s.fin = true;
      if (r.type === RESET) s.reset = true;
      if (r.type === STOP) s.stopped = true;
      s.wake();
    }
    for (const w of this.waiters.splice(0)) w();
  }

  /** Wait until pick returns a value, after each record. */
  async until<T>(pick: () => T | undefined, ms: number, what: string): Promise<T> {
    const end = Date.now() + ms;
    for (;;) {
      const v = pick();
      if (v !== undefined) return v;
      const left = end - Date.now();
      if (left <= 0) throw new Error("timed out waiting for " + what);
      await new Promise<void>((res) => {
        const t = setTimeout(res, left);
        this.waiters.push(() => {
          clearTimeout(t);
          res();
        });
      });
    }
  }

  /** The next stream the client opens, with its StreamOpen. */
  async accept(ms = 5000): Promise<[ServerStream, messages.StreamOpen]> {
    const s = await this.until(() => this.opened.shift(), ms, "a client stream");
    const f = await s.frame(Type.STREAM_OPEN, ms);
    return [s, messages.StreamOpen.decode(f.body)];
  }

  /** Open a server stream and send its StreamOpen. */
  open(op: Partial<messages.StreamOpen>): ServerStream {
    const id = this.nextID;
    this.nextID += 2;
    const s = new ServerStream(this, id);
    this.streams.set(id, s);
    this.rec(OPEN, id);
    s.write(Type.STREAM_OPEN, messages.StreamOpen.encode(messages.StreamOpen.create(op)));
    return s;
  }

  /** The largest connection window the client granted. */
  connWindow(): number {
    let w = 16 << 20;
    for (const r of this.recs) if (r.type === WINDOW && r.id === 0) w = Math.max(w, Number(Buffer.from(r.payload).readBigUInt64BE()));
    return w;
  }

  /** The control stream, after Hello and Auth: send Welcome. */
  async welcome(w: Partial<messages.Welcome>): Promise<[ServerStream, messages.Hello]> {
    const [ctl, op] = await this.accept();
    if (op.family !== Family.CONTROL) throw new Error("the first stream is not the control stream");
    const hello = messages.Hello.decode((await ctl.frame(Type.HELLO)).body);
    await ctl.frame(Type.AUTH);
    ctl.write(Type.WELCOME, messages.Welcome.encode(messages.Welcome.create({ sessionId: new Uint8Array(16), resumeToken: new Uint8Array([1, 2, 3]), ...w })));
    return [ctl, hello];
  }

  close(): void {
    this.sock.destroy();
  }
}

/** A TLS listener on 127.0.0.1 that hands each connection to the test as a Peer. */
export class FakeServer {
  private server: Server;
  private dir: string;
  readonly pin: string;
  private peers: Peer[] = [];
  private all: Peer[] = [];
  private waiters: (() => void)[] = [];
  port = 0;
  readonly signer: KeySigner;

  private constructor(server: Server, dir: string, pin: string, signer: KeySigner) {
    this.server = server;
    this.dir = dir;
    this.pin = pin;
    this.signer = signer;
  }

  static async start(): Promise<FakeServer> {
    const dir = mkdtempSync(join(tmpdir(), "trp-fake-"));
    const key = join(dir, "tls.key");
    const cert = join(dir, "tls.crt");
    execFileSync("openssl", ["req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", key, "-out", cert, "-days", "1", "-subj", "/CN=trp-test"], { stdio: "ignore" });
    execFileSync("ssh-keygen", ["-q", "-t", "ed25519", "-N", "", "-C", "test", "-f", join(dir, "id")]);
    const signer = parseKey(readFileSync(join(dir, "id"), "utf8"));
    const spki = createPublicKey(readFileSync(cert)).export({ type: "spki", format: "der" });
    const pin = pinText(createHash("sha256").update(spki).digest());
    const server = createServer({ key: readFileSync(key), cert: readFileSync(cert), ALPNProtocols: ["tuios/1"], minVersion: "TLSv1.3" });
    const fs = new FakeServer(server, dir, pin, signer);
    server.on("secureConnection", (sock) => {
      const p = new Peer(sock);
      fs.peers.push(p);
      fs.all.push(p);
      for (const w of fs.waiters.splice(0)) w();
    });
    await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
    fs.port = (server.address() as { port: number }).port;
    return fs;
  }

  async peer(ms = 5000): Promise<Peer> {
    const end = Date.now() + ms;
    for (;;) {
      const p = this.peers.shift();
      if (p) return p;
      if (Date.now() > end) throw new Error("no client connected");
      await new Promise<void>((r) => {
        const t = setTimeout(r, 50);
        this.waiters.push(() => {
          clearTimeout(t);
          r();
        });
      });
    }
  }

  /** Connect a client and run the handshake with welcome. */
  async connect(welcome: Partial<messages.Welcome> = {}, opts: { resumeToken?: Uint8Array } = {}): Promise<{ c: Client; peer: Peer; ctl: ServerStream; hello: messages.Hello }> {
    const cp = connect("tuios://127.0.0.1:" + this.port, { pin: this.pin, signers: [this.signer], heartbeatMs: 60_000, ...opts });
    const peer = await this.peer();
    const [ctl, hello] = await peer.welcome(welcome);
    return { c: await cp, peer, ctl, hello };
  }

  close(): void {
    for (const p of this.all) p.close();
    this.server.close();
    rmSync(this.dir, { recursive: true, force: true });
  }
}

export { u64 };
