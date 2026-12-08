// TRP frames (section 3 of docs/protocol/TRP.md).
//
// A frame is a varint type, a varint length and the body. Both varints must
// be in their shortest form, and a body is at most 1 MiB.

import { DecodeError, Writer, consumeVarint, varintBytes } from "./wire.ts";

export const MAX_SIZE = 1 << 20;

/** A malformed frame or frame header. */
export class FrameError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "FrameError";
  }
}

/** The bytes end inside a frame. */
export class FrameTruncated extends FrameError {
  constructor(message: string) {
    super(message);
    this.name = "FrameTruncated";
  }
}

/** Frame types (section 3.2). */
export const Type = {
  STREAM_OPEN: 0x01,
  ERROR: 0x02,
  PING: 0x03,
  PONG: 0x04,
  HELLO: 0x08,
  WELCOME: 0x09,
  AUTH: 0x0a,
  AUTH_RESULT: 0x0b,
  AUTH_CHALLENGE: 0x0c,
  VERB: 0x10,
  VERB_RESULT: 0x11,
  EVENT: 0x12,
  ATTACH: 0x13,
  PANE_OUTPUT_HEADER: 0x20,
  PANE_OUTPUT: 0x21,
  PANE_STATE: 0x22,
  PANE_STATE_ACK: 0x23,
  INPUT: 0x24,
  INPUT_ACK: 0x25,
  PRESENCE: 0x26,
  IMAGE_BEGIN: 0x30,
  IMAGE_CHUNK: 0x31,
  IMAGE_REF: 0x32,
  IMAGE_HAVE: 0x33,
  TRANSFER_OFFER: 0x38,
  TRANSFER_ACCEPT: 0x39,
  TRANSFER_CHUNK: 0x3a,
  TRANSFER_END: 0x3b,
  AGENT: 0x40,
} as const;

/** Stream families (section 4.1). */
export const Family = {
  CONTROL: 1,
  EVENTS: 2,
  PANE_OUTPUT: 3,
  INPUT: 4,
  GRAPHICS: 5,
  TRANSFER: 6,
  FORWARD: 7,
  ATTACH: 8,
  DAEMON: 9,
  PANE_STATE: 10,
} as const;

export interface Frame {
  type: number;
  body: Uint8Array;
}

function headerVarint(b: Uint8Array, i: number): [number, number] {
  let v: bigint;
  let j: number;
  try {
    [v, j] = consumeVarint(b, i);
  } catch (e) {
    if (e instanceof DecodeError && e.message.includes("truncated")) {
      throw new FrameTruncated("the bytes end inside a frame header");
    }
    throw new FrameError((e as Error).message);
  }
  if (j - i !== varintBytes(v).length) throw new FrameError("a frame header varint is longer than its shortest form");
  if (v > BigInt(Number.MAX_SAFE_INTEGER)) return [Number.MAX_SAFE_INTEGER, j];
  return [Number(v), j];
}

/** Split the first frame off b. Returns the frame and the rest. */
export function parse(b: Uint8Array): [Frame, Uint8Array] {
  const [type, i] = headerVarint(b, 0);
  const [n, j] = headerVarint(b, i);
  if (n > MAX_SIZE) throw new FrameError(`a frame body of ${n} bytes is over the 1 MiB limit`);
  if (b.length - j < n) throw new FrameTruncated("the bytes end inside a frame body");
  return [{ type, body: b.slice(j, j + n) }, b.subarray(j + n)];
}

/** The bytes of one frame. */
export function encode(type: number, body: Uint8Array = new Uint8Array(0)): Uint8Array {
  if (body.length > MAX_SIZE) throw new FrameError(`a frame body of ${body.length} bytes is over the 1 MiB limit`);
  const w = new Writer(body.length + 8);
  w.varint(type);
  w.varint(body.length);
  w.bytes(body);
  return w.finish();
}

/** A source of bytes: read returns the next chunk, or null at the end. */
export interface ByteSource {
  read(): Promise<Uint8Array | null>;
}

/** Reads frames, or exact byte counts, from a ByteSource. */
export class FrameReader {
  private src: ByteSource;
  private buf: Uint8Array = new Uint8Array(0);
  private eof = false;

  constructor(src: ByteSource) {
    this.src = src;
  }

  /** The bytes read from the source and not used yet. */
  get buffered(): number {
    return this.buf.length;
  }

  private async fill(): Promise<boolean> {
    if (this.eof) return false;
    const chunk = await this.src.read();
    if (chunk === null) {
      this.eof = true;
      return false;
    }
    if (chunk.length === 0) return true;
    if (this.buf.length === 0) {
      this.buf = chunk;
    } else {
      const b = new Uint8Array(this.buf.length + chunk.length);
      b.set(this.buf);
      b.set(chunk, this.buf.length);
      this.buf = b;
    }
    return true;
  }

  /** Read exactly n bytes. Returns null when the source ends first and nothing was read; throws when it ends inside. */
  async readExactly(n: number): Promise<Uint8Array | null> {
    while (this.buf.length < n) {
      if (!(await this.fill())) {
        if (this.buf.length === 0) return null;
        throw new FrameTruncated("the stream ends inside a message");
      }
    }
    const out = this.buf.slice(0, n);
    this.buf = this.buf.subarray(n);
    return out;
  }

  /** Read a line that ends in a newline. The newline is not returned. Null at the end. */
  async readLine(max = 1 << 20): Promise<Uint8Array | null> {
    for (;;) {
      const i = this.buf.indexOf(0x0a);
      if (i >= 0) {
        const out = this.buf.slice(0, i);
        this.buf = this.buf.subarray(i + 1);
        return out;
      }
      if (this.buf.length > max) throw new FrameError("a line is too long");
      if (!(await this.fill())) {
        if (this.buf.length === 0) return null;
        const out = this.buf;
        this.buf = new Uint8Array(0);
        return out;
      }
    }
  }

  /** Read the next frame. Returns null at a clean end of the stream. */
  async read(): Promise<Frame | null> {
    for (;;) {
      if (this.buf.length > 0) {
        try {
          const [f, rest] = parse(this.buf);
          this.buf = rest;
          return f;
        } catch (e) {
          if (!(e instanceof FrameTruncated)) throw e;
        }
      }
      if (!(await this.fill())) {
        if (this.buf.length === 0) return null;
        throw new FrameTruncated("the stream ends inside a frame");
      }
    }
  }
}
