// The carrier under a TRP session: a connection with streams.
//
// The TCP carrier (tcp.ts, Node) and the WebTransport carrier (a browser)
// implement Conn. The session code in client.ts sees only this interface.

import type { ByteSource } from "./frame.ts";

/** One reliable, ordered, bidirectional byte stream. */
export interface Stream extends ByteSource {
  readonly id: number;
  /** The next bytes, or null at the end of the stream. Throws when the peer reset it. */
  read(): Promise<Uint8Array | null>;
  /** Send b. Resolves when the carrier took the bytes. */
  write(b: Uint8Array): Promise<void>;
  /** End this side's writes. The peer reads the end of the stream and can still answer. */
  closeWrite(): Promise<void>;
  /** End this side's writes and stop reading. Bytes already written still arrive. */
  close(): void;
  /** Reset both directions at once and drop any unsent bytes. */
  abort(code?: number): void;
}

/** Why a connection closed. code is the TRP error code of the peer, when it gave one. */
export interface CloseInfo {
  code?: number;
  reason: string;
  remote: boolean;
}

/** One connection between a client and a server. */
export interface Conn {
  /** "tcp" or "webtransport". */
  readonly kind: string;
  /** Open a new stream. The peer sees it once this side writes to it. */
  openStream(): Promise<Stream>;
  /** Wait for a stream the peer opened. Null once the connection closed. */
  acceptStream(): Promise<Stream | null>;
  /**
   * TLS exporter output (RFC 8446 section 7.5), or undefined when the carrier
   * has none, as in a browser. The session then uses the binding of section 5.6.
   */
  exportKeyingMaterial(label: string, length: number): Uint8Array | undefined;
  /**
   * On a carrier without a TLS exporter: the SHA-256 of the DER certificate
   * that the client pinned. The key proof signs it with the nonce of the
   * AuthChallenge (section 5.6).
   */
  readonly certHash?: Uint8Array;
  /** Close the connection and tell the peer the code and the reason. */
  close(code: number, reason: string): void;
  /** Resolves when the connection closed, for any reason. */
  readonly closed: Promise<CloseInfo>;
}

/** The server key does not match the pin. */
export class PinMismatch extends Error {
  constructor(message = "the server key does not match the pin") {
    super(message);
    this.name = "PinMismatch";
  }
}

/** The connection closed. code and reason are the close code and reason of the peer, when it gave one. */
export class ConnectionClosed extends Error {
  code: number | undefined;
  reason: string;

  constructor(message: string, code?: number, reason = "") {
    super(message);
    this.name = "ConnectionClosed";
    this.code = code;
    this.reason = reason;
  }
}
