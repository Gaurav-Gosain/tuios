// The WebTransport carrier of TRP (section 2.5 of docs/protocol/TRP.md), for
// a browser. Each bidirectional WebTransport stream is one TRP stream.
//
// A browser cannot read the TLS exporter, so the session signs the binding
// value of section 5.6 over the certificate hash that this carrier pinned.

import { ConnectionClosed, PinMismatch } from "./carrier.ts";
import type { CloseInfo, Conn, Stream } from "./carrier.ts";
import { fromHex } from "./bytes.ts";

/** The path of the WebTransport endpoint of a TRP server. */
export const WEBTRANSPORT_PATH = "/trp";

/** The WebTransport API is missing, as in Node or in an old browser. */
export class NoWebTransport extends Error {
  constructor(message = "this browser has no WebTransport") {
    super(message);
    this.name = "NoWebTransport";
  }
}

/** True when this runtime has the WebTransport API. */
export function hasWebTransport(): boolean {
  return typeof (globalThis as { WebTransport?: unknown }).WebTransport === "function";
}

/** Options of dialWebTransport. */
export interface WebTransportOptions {
  /**
   * The SHA-256 of the DER certificate of the server, as 32 bytes or 64 hex
   * digits. The browser accepts only that certificate. The key proof signs
   * it, so give one hash: the newest one the server published.
   */
  certHash: Uint8Array | string;
}

/** Open a WebTransport session to url, such as "https://host:7878/trp". */
export async function dialWebTransport(url: string, opts: WebTransportOptions): Promise<Conn> {
  if (!hasWebTransport()) throw new NoWebTransport();
  const certHash = typeof opts.certHash === "string" ? fromHex(opts.certHash) : opts.certHash;
  if (certHash.length !== 32) throw new PinMismatch("a certificate hash is 32 bytes");
  const wt = new WebTransport(url, {
    serverCertificateHashes: [{ algorithm: "sha-256", value: certHash as Uint8Array<ArrayBuffer> }],
    allowPooling: false,
    requireUnreliable: false,
  });
  try {
    await wt.ready;
  } catch (e) {
    throw new ConnectionClosed(`cannot open a WebTransport session to ${url}: ${(e as Error).message ?? e}`);
  }
  return new WTConn(wt, certHash);
}

class WTConn implements Conn {
  readonly kind = "webtransport";
  readonly certHash: Uint8Array;
  readonly closed: Promise<CloseInfo>;
  private wt: WebTransport;
  private incoming: ReadableStreamDefaultReader<WebTransportBidirectionalStream>;
  private nextOut = 1;
  private nextIn = 0;
  private localClose = false;

  constructor(wt: WebTransport, certHash: Uint8Array) {
    this.wt = wt;
    this.certHash = certHash;
    this.incoming = wt.incomingBidirectionalStreams.getReader();
    this.closed = wt.closed.then(
      (info): CloseInfo => {
        const remote = !this.localClose;
        return info.closeCode === 0 && info.reason === "" && !remote
          ? { reason: "", remote }
          : { code: info.closeCode, reason: info.reason ?? "", remote };
      },
      (e: unknown): CloseInfo => ({ reason: (e as Error)?.message ?? String(e), remote: !this.localClose }),
    );
  }

  async openStream(): Promise<Stream> {
    const s = await this.wt.createBidirectionalStream();
    const id = this.nextOut;
    this.nextOut += 2;
    return new WTStream(s, id);
  }

  async acceptStream(): Promise<Stream | null> {
    try {
      const r = await this.incoming.read();
      if (r.done) return null;
      const id = this.nextIn;
      this.nextIn += 2;
      return new WTStream(r.value, id);
    } catch {
      return null;
    }
  }

  exportKeyingMaterial(): undefined {
    return undefined;
  }

  close(code: number, reason: string): void {
    this.localClose = true;
    try {
      this.wt.close({ closeCode: code, reason });
    } catch {
      // Already closed.
    }
  }
}

class WTStream implements Stream {
  readonly id: number;
  private reader: ReadableStreamDefaultReader<Uint8Array>;
  private writer: WritableStreamDefaultWriter<Uint8Array>;
  private ended = false;

  constructor(s: WebTransportBidirectionalStream, id: number) {
    this.id = id;
    this.reader = s.readable.getReader() as ReadableStreamDefaultReader<Uint8Array>;
    this.writer = s.writable.getWriter();
  }

  async read(): Promise<Uint8Array | null> {
    const r = await this.reader.read();
    if (r.done) return null;
    return r.value;
  }

  async write(b: Uint8Array): Promise<void> {
    await this.writer.write(b);
  }

  async closeWrite(): Promise<void> {
    if (this.ended) return;
    this.ended = true;
    await this.writer.close();
  }

  close(): void {
    void this.closeWrite().catch(() => {});
    void this.reader.cancel().catch(() => {});
  }

  abort(code = 0): void {
    this.ended = true;
    void this.writer.abort(new WebTransportError("reset", { streamErrorCode: code & 0xff })).catch(() => {});
    void this.reader.cancel().catch(() => {});
  }
}
