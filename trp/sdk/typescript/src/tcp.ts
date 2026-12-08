// The TCP carrier of TRP (section 2.3 of the spec), for Node.
//
// TLS 1.3 over TCP with ALPN tuios/1 and the stream multiplexer of section
// 2.3. The client checks the key of the server against a pin, the SHA-256 of
// its DER SubjectPublicKeyInfo. Node has no QUIC, so this is the carrier of
// the SDK in Node. A browser uses WebTransport.

import { connect as tlsConnect } from "node:tls";
import type { TLSSocket } from "node:tls";
import { createHash, timingSafeEqual } from "node:crypto";
import { isIP } from "node:net";
import { ConnectionClosed, PinMismatch } from "./carrier.ts";
import type { CloseInfo, Conn, Stream } from "./carrier.ts";
import { fromBase64, toRawBase64, utf8 } from "./bytes.ts";

export const ALPN = "tuios/1";
export const DEFAULT_PORT = 7878;

const HEADER = 9;
const MAX_PAYLOAD = 64 << 10;
const CHUNK = 16 << 10;
const STREAM_WINDOW = 1 << 20;
const CONN_WINDOW = 16 << 20;
const MAX_REASON = 1024;
const MAX_STREAMS = 256;

const OPEN = 1;
const DATA = 2;
const FIN = 3;
const RESET = 4;
const WINDOW = 5;
const DATAGRAM = 6;
const CLOSE = 7;
const STOP = 8;
const PING = 9;
const PONG = 10;

/** Read a pin in its text form, SHA256: and 43 base64 characters. */
export function parsePin(text: string): Uint8Array {
  const rest = text.startsWith("SHA256:") ? text.slice(7) : "";
  if (rest.length !== 43 || !/^[A-Za-z0-9+/]+$/.test(rest)) throw new Error("a pin is SHA256: and 43 base64 characters");
  const raw = fromBase64(rest);
  if (raw.length !== 32) throw new Error("a pin is SHA256: and 43 base64 characters");
  return raw;
}

export function pinText(raw: Uint8Array): string {
  return "SHA256:" + toRawBase64(raw);
}

function header(type: number, stream: number, len: number): Buffer {
  const h = Buffer.allocUnsafe(HEADER);
  h[0] = type;
  h.writeUInt32BE(stream >>> 0, 1);
  h.writeUInt32BE(len, 5);
  return h;
}

function u64(n: number | bigint): Buffer {
  const b = Buffer.allocUnsafe(8);
  b.writeBigUInt64BE(BigInt(n));
  return b;
}

class Waiter {
  private waiters: (() => void)[] = [];

  wait(): Promise<void> {
    return new Promise((r) => this.waiters.push(r));
  }

  wake(): void {
    const w = this.waiters;
    this.waiters = [];
    for (const r of w) r();
  }
}

class MuxStream implements Stream {
  readonly id: number;
  private m: MuxConn;
  private chunks: Uint8Array[] = [];
  private bufLen = 0;
  recvd = 0;
  consumed = 0;
  recvLimit = STREAM_WINDOW;
  sent = 0;
  sendLimit = STREAM_WINDOW;
  recvFin = false;
  readClosed = false;
  sentFin = false;
  reset = false;
  stopped = false;
  gone = false;
  readable = new Waiter();
  writable = new Waiter();

  constructor(m: MuxConn, id: number) {
    this.m = m;
    this.id = id;
  }

  /** Data from the peer. Returns false when it breaks the window. */
  push(b: Uint8Array): boolean {
    if (this.recvFin || this.recvd + b.length > this.recvLimit) return false;
    this.recvd += b.length;
    if (this.readClosed || this.reset) {
      this.consumed += b.length;
      this.m.consumed(b.length);
      return true;
    }
    this.chunks.push(b);
    this.bufLen += b.length;
    this.readable.wake();
    return true;
  }

  finished(): boolean {
    if (this.gone) return false;
    if (this.reset || ((this.sentFin || this.stopped) && ((this.recvFin && this.bufLen === 0) || this.readClosed))) {
      this.gone = true;
      return true;
    }
    return false;
  }

  wake(): void {
    this.readable.wake();
    this.writable.wake();
  }

  async read(): Promise<Uint8Array | null> {
    for (;;) {
      const c = this.chunks.shift();
      if (c) {
        this.bufLen -= c.length;
        this.consumed += c.length;
        this.m.consumed(c.length);
        if (this.recvLimit - this.consumed < STREAM_WINDOW / 2 && !this.recvFin) {
          this.recvLimit = this.consumed + STREAM_WINDOW;
          this.m.control(WINDOW, this.id, u64(this.recvLimit));
        }
        if (this.finished()) this.m.forget(this);
        return c;
      }
      if (this.reset) throw new ConnectionClosed("the peer reset the stream");
      if (this.recvFin) return null;
      if (this.readClosed) return null;
      if (this.m.isClosed) throw this.m.closeError();
      await this.readable.wait();
    }
  }

  private wlock: Promise<void> = Promise.resolve();

  /**
   * Send b. Writes on one stream go out one after the other, whole: a large
   * write waits for the window in parts, and a second write must not land
   * between those parts.
   */
  write(b: Uint8Array): Promise<void> {
    const p = this.wlock.then(() => this.writeNow(b));
    this.wlock = p.catch(() => {});
    return p;
  }

  private async writeNow(b: Uint8Array): Promise<void> {
    let off = 0;
    while (off < b.length) {
      if (this.reset || this.stopped) throw new ConnectionClosed("the peer reset the stream");
      if (this.sentFin) throw new ConnectionClosed("the stream is closed");
      if (this.m.isClosed) throw this.m.closeError();
      const room = Math.min(this.sendLimit - this.sent, this.m.connSendLimit - this.m.connSent);
      if (room <= 0) {
        await Promise.race([this.writable.wait(), this.m.connWritable.wait()]);
        continue;
      }
      const n = Math.min(b.length - off, CHUNK, room);
      this.sent += n;
      this.m.connSent += n;
      await this.m.send(DATA, this.id, b.subarray(off, off + n));
      off += n;
    }
  }

  closeWrite(): Promise<void> {
    const p = this.wlock.then(() => this.closeWriteNow());
    this.wlock = p.catch(() => {});
    return p;
  }

  private async closeWriteNow(): Promise<void> {
    if (this.sentFin || this.reset) return;
    this.sentFin = true;
    const done = this.finished();
    if (!this.m.isClosed) await this.m.send(FIN, this.id);
    if (done) this.m.forget(this);
  }

  close(): void {
    const stop = !this.readClosed && !this.recvFin && !this.reset;
    this.readClosed = true;
    if (this.bufLen > 0) {
      this.consumed += this.bufLen;
      this.m.consumed(this.bufLen);
    }
    this.chunks = [];
    this.bufLen = 0;
    if (stop) this.m.control(STOP, this.id, u64(0));
    void this.closeWrite().catch(() => {});
    if (this.finished()) this.m.forget(this);
    this.wake();
  }

  abort(code = 0): void {
    if (this.reset) return;
    this.reset = true;
    if (this.bufLen > 0) {
      this.consumed += this.bufLen;
      this.m.consumed(this.bufLen);
    }
    this.chunks = [];
    this.bufLen = 0;
    this.m.control(RESET, this.id, u64(code));
    this.m.forget(this);
    this.wake();
  }
}

class MuxConn implements Conn {
  readonly kind = "tcp";
  private sock: TLSSocket;
  private streams = new Map<number, MuxStream>();
  private nextID = 1;
  private peerHighest = 0;
  private peerOpen = 0;
  private acceptQueue: MuxStream[] = [];
  private acceptWaiter = new Waiter();
  private connRecvLimit = CONN_WINDOW;
  private connRecvd = 0;
  private connConsumed = 0;
  connSendLimit = CONN_WINDOW;
  connSent = 0;
  connWritable = new Waiter();
  private inbuf: Buffer = Buffer.alloc(0);
  private closeInfo: CloseInfo | undefined;
  private resolveClosed!: (c: CloseInfo) => void;
  readonly closed: Promise<CloseInfo>;

  constructor(sock: TLSSocket) {
    this.sock = sock;
    this.closed = new Promise((r) => (this.resolveClosed = r));
    sock.setNoDelay(true);
    sock.on("data", (d: Buffer) => this.onData(d));
    sock.on("end", () => this.shutdown({ reason: "the connection to the server ended", remote: true }));
    sock.on("close", () => this.shutdown({ reason: "the connection to the server ended", remote: true }));
    sock.on("error", (e) => this.shutdown({ reason: e.message, remote: false }));
  }

  get isClosed(): boolean {
    return this.closeInfo !== undefined;
  }

  closeError(): ConnectionClosed {
    const c = this.closeInfo;
    if (!c || c.code === undefined) return new ConnectionClosed(c?.reason || "the connection is closed");
    let msg = `the server closed the connection (code ${c.code})`;
    if (!c.remote) msg = `the connection closed (code ${c.code})`;
    if (c.reason) msg += `: ${c.reason}`;
    return new ConnectionClosed(msg, c.code, c.reason);
  }

  exportKeyingMaterial(label: string, length: number): Uint8Array {
    // In TLS 1.3 no context and an empty context are the same (RFC 8446
    // section 7.5), and Go passes none.
    return new Uint8Array(this.sock.exportKeyingMaterial(length, label, Buffer.alloc(0)));
  }

  private shutdown(info: CloseInfo): void {
    if (this.closeInfo) return;
    this.closeInfo = info;
    this.sock.destroy();
    for (const s of this.streams.values()) s.wake();
    this.acceptWaiter.wake();
    this.connWritable.wake();
    this.resolveClosed(info);
  }

  async send(type: number, id: number, payload?: Uint8Array): Promise<void> {
    if (this.isClosed) throw this.closeError();
    const len = payload ? payload.length : 0;
    const h = header(type, id, len);
    const ok = len > 0 ? this.sock.write(Buffer.concat([h, payload!])) : this.sock.write(h);
    if (!ok) {
      await new Promise<void>((r) => {
        const done = () => {
          this.sock.off("drain", done);
          this.sock.off("close", done);
          r();
        };
        this.sock.once("drain", done);
        this.sock.once("close", done);
      });
    }
  }

  /** Queue a control record. It never waits. */
  control(type: number, id: number, payload?: Uint8Array): void {
    if (this.isClosed) return;
    const len = payload ? payload.length : 0;
    const h = header(type, id, len);
    this.sock.write(len > 0 ? Buffer.concat([h, payload!]) : h);
  }

  consumed(n: number): void {
    this.connConsumed += n;
    if (this.connRecvLimit - this.connConsumed < CONN_WINDOW / 2) {
      this.connRecvLimit = this.connConsumed + CONN_WINDOW;
      this.control(WINDOW, 0, u64(this.connRecvLimit));
    }
  }

  forget(s: MuxStream): void {
    if (this.streams.get(s.id) === s) {
      this.streams.delete(s.id);
      if (this.peerInitiated(s.id)) this.peerOpen--;
    }
  }

  private peerInitiated(id: number): boolean {
    return id % 2 === 0;
  }

  async openStream(): Promise<Stream> {
    if (this.isClosed) throw this.closeError();
    if (this.streams.size >= 2 * MAX_STREAMS) throw new ConnectionClosed("too many open streams");
    const id = this.nextID;
    this.nextID += 2;
    const s = new MuxStream(this, id);
    this.streams.set(id, s);
    await this.send(OPEN, id);
    return s;
  }

  async acceptStream(): Promise<Stream | null> {
    for (;;) {
      const s = this.acceptQueue.shift();
      if (s) return s;
      if (this.isClosed) return null;
      await this.acceptWaiter.wait();
    }
  }

  close(code: number, reason: string): void {
    if (this.isClosed) return;
    const r = utf8(reason).subarray(0, MAX_REASON);
    this.control(CLOSE, 0, Buffer.concat([u64(code), r]));
    this.sock.end();
    this.shutdown({ code, reason, remote: false });
  }

  private protocolError(): void {
    this.control(CLOSE, 0, u64(1));
    this.shutdown({ code: 1, reason: "a record breaks the rules of the TCP carrier", remote: false });
  }

  private onData(d: Buffer): void {
    this.inbuf = this.inbuf.length === 0 ? d : Buffer.concat([this.inbuf, d]);
    while (!this.isClosed && this.inbuf.length >= HEADER) {
      const type = this.inbuf[0]!;
      const id = this.inbuf.readUInt32BE(1);
      const n = this.inbuf.readUInt32BE(5);
      if (type < OPEN || type > PONG || n > MAX_PAYLOAD) {
        this.protocolError();
        return;
      }
      if (this.inbuf.length < HEADER + n) return;
      const payload = new Uint8Array(this.inbuf.subarray(HEADER, HEADER + n));
      this.inbuf = this.inbuf.subarray(HEADER + n);
      if (!this.handle(type, id, payload)) {
        this.protocolError();
        return;
      }
    }
  }

  private handle(type: number, id: number, p: Uint8Array): boolean {
    switch (type) {
      case DATAGRAM:
        return id === 0;
      case PING:
        if (id !== 0 || p.length !== 8) return false;
        this.control(PONG, 0, p);
        return true;
      case PONG:
        return id === 0 && p.length === 8;
      case CLOSE: {
        if (id !== 0 || p.length < 8 || p.length > 8 + MAX_REASON) return false;
        const code = Number(Buffer.from(p.subarray(0, 8)).readBigUInt64BE());
        this.shutdown({ code, reason: new TextDecoder().decode(p.subarray(8)), remote: true });
        return true;
      }
      case WINDOW: {
        if (p.length !== 8) return false;
        const limit = Number(Buffer.from(p).readBigUInt64BE());
        if (id === 0) {
          if (limit > this.connSendLimit) this.connSendLimit = limit;
          this.connWritable.wake();
          return true;
        }
        break;
      }
      case OPEN: {
        if (id === 0 || p.length !== 0 || !this.peerInitiated(id) || id <= this.peerHighest) return false;
        this.peerHighest = id;
        if (this.peerOpen >= MAX_STREAMS) {
          this.control(RESET, id, u64(0));
          return true;
        }
        const s = new MuxStream(this, id);
        this.streams.set(id, s);
        this.peerOpen++;
        this.acceptQueue.push(s);
        this.acceptWaiter.wake();
        return true;
      }
    }
    if (id === 0) return false;
    const s = this.streams.get(id);
    const known = id <= this.peerHighest || (!this.peerInitiated(id) && id < this.nextID);
    if (type === DATA) {
      if (this.connRecvd + p.length > this.connRecvLimit) return false;
      this.connRecvd += p.length;
    }
    if (!known) return false;
    if (!s) {
      if (type === DATA) this.consumed(p.length);
      return true;
    }
    switch (type) {
      case DATA:
        if (!s.push(p)) return false;
        break;
      case FIN:
        s.recvFin = true;
        break;
      case RESET:
        s.reset = true;
        break;
      case STOP:
        s.stopped = true;
        break;
      case WINDOW: {
        const limit = Number(Buffer.from(p).readBigUInt64BE());
        if (limit > s.sendLimit) s.sendLimit = limit;
        break;
      }
      default:
        return false;
    }
    s.wake();
    if (s.finished()) this.forget(s);
    return true;
  }
}

/** Options of dialTCP. */
export interface DialOptions {
  /** The SNI name. Defaults to host when it is a name. */
  serverName?: string;
  /** Give up on the TLS handshake after this many milliseconds. Default 10 s. */
  timeoutMs?: number;
}

/** Dial host:port over TLS 1.3 and TCP, check the server key against pin, and start the multiplexer. */
export function dialTCP(host: string, port: number, pin: Uint8Array, opts: DialOptions = {}): Promise<Conn> {
  return new Promise((resolve, reject) => {
    const servername = opts.serverName ?? (isIP(host) ? undefined : host);
    const sock = tlsConnect({
      host,
      port,
      servername,
      ALPNProtocols: [ALPN],
      minVersion: "TLSv1.3",
      // The server key is pinned below. There is no certificate authority.
      rejectUnauthorized: false,
    });
    const timer = setTimeout(() => {
      sock.destroy();
      reject(new ConnectionClosed("the TLS handshake timed out"));
    }, opts.timeoutMs ?? 10_000);
    sock.once("error", (e) => {
      clearTimeout(timer);
      reject(e);
    });
    sock.once("secureConnect", () => {
      clearTimeout(timer);
      if (sock.alpnProtocol !== ALPN) {
        sock.destroy();
        reject(new ConnectionClosed("the server did not agree to protocol tuios/1"));
        return;
      }
      const cert = sock.getPeerX509Certificate();
      const spki = cert?.publicKey.export({ type: "spki", format: "der" });
      const got = spki ? createHash("sha256").update(spki).digest() : Buffer.alloc(32);
      if (!spki || got.length !== pin.length || !timingSafeEqual(got, pin)) {
        sock.destroy();
        reject(new PinMismatch());
        return;
      }
      sock.removeAllListeners("error");
      resolve(new MuxConn(sock));
    });
  });
}
