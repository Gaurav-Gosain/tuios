// Protobuf wire format primitives for TRP.
//
// The rules follow the Go package tuios.dev/trp/wire: varints are at most ten
// bytes, field number 0 and numbers above 2**29-1 are refused, wire types 6
// and 7 are refused, and a group is skipped only when its end tag matches.

export const VARINT = 0;
export const FIXED64 = 1;
export const BYTES = 2;
export const START_GROUP = 3;
export const END_GROUP = 4;
export const FIXED32 = 5;

export const MAX_FIELD_NUMBER = (1 << 29) - 1;
export const MAX_DEPTH = 100;

/** Malformed protobuf bytes. */
export class DecodeError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "DecodeError";
  }
}

const MASK64 = (1n << 64n) - 1n;

/** A growable byte buffer. */
export class Writer {
  buf: Uint8Array;
  len = 0;

  constructor(size = 64) {
    this.buf = new Uint8Array(size);
  }

  private grow(n: number): void {
    if (this.len + n <= this.buf.length) return;
    let size = this.buf.length * 2;
    while (size < this.len + n) size *= 2;
    const b = new Uint8Array(size);
    b.set(this.buf.subarray(0, this.len));
    this.buf = b;
  }

  byte(b: number): void {
    this.grow(1);
    this.buf[this.len++] = b;
  }

  bytes(b: Uint8Array): void {
    this.grow(b.length);
    this.buf.set(b, this.len);
    this.len += b.length;
  }

  /** Append an unsigned varint. A number must be a safe integer of at least 0. */
  varint(v: number | bigint): void {
    if (typeof v === "number" && v >= 0 && v <= 0xffffffff) {
      this.grow(5);
      while (v >= 0x80) {
        this.buf[this.len++] = (v & 0x7f) | 0x80;
        v = v >>> 7;
      }
      this.buf[this.len++] = v;
      return;
    }
    let x = BigInt(v) & MASK64;
    this.grow(10);
    while (x >= 0x80n) {
      this.buf[this.len++] = Number(x & 0x7fn) | 0x80;
      x >>= 7n;
    }
    this.buf[this.len++] = Number(x);
  }

  finish(): Uint8Array {
    return this.buf.slice(0, this.len);
  }
}

/** The bytes of one varint. */
export function varintBytes(v: number | bigint): Uint8Array {
  const w = new Writer(10);
  w.varint(v);
  return w.finish();
}

/** Read a varint at b[i]. Returns the value and the new index. */
export function consumeVarint(b: Uint8Array, i: number): [bigint, number] {
  // Fast path: up to four bytes fit in 28 bits.
  let lo = 0;
  for (let k = 0; k < 4; k++) {
    if (i >= b.length) throw new DecodeError("truncated varint");
    const c = b[i++]!;
    lo |= (c & 0x7f) << (7 * k);
    if (c < 0x80) return [BigInt(lo >>> 0), i];
  }
  let v = BigInt(lo >>> 0);
  let shift = 28n;
  for (let k = 4; k < 10; k++) {
    if (i >= b.length) throw new DecodeError("truncated varint");
    const c = b[i++]!;
    if (k === 9 && c > 1) throw new DecodeError("varint overflows 64 bits");
    v |= BigInt(c & 0x7f) << shift;
    if (c < 0x80) return [v, i];
    shift += 7n;
  }
  throw new DecodeError("varint overflows 64 bits");
}

/** Read a varint that must fit a safe integer, such as a length. */
export function consumeSmallVarint(b: Uint8Array, i: number): [number, number] {
  const [v, j] = consumeVarint(b, i);
  if (v > BigInt(Number.MAX_SAFE_INTEGER)) throw new DecodeError("length is too large");
  return [Number(v), j];
}

/** Read a field tag. Returns the field number, the wire type and the new index. */
export function consumeTag(b: Uint8Array, i: number): [number, number, number] {
  const [v, j] = consumeVarint(b, i);
  const num = v >> 3n;
  const typ = Number(v & 7n);
  if (num === 0n || num > BigInt(MAX_FIELD_NUMBER)) throw new DecodeError("invalid field number");
  if (typ > 5) throw new DecodeError("invalid wire type");
  return [Number(num), typ, j];
}

/** Read a length-delimited value. Returns a view of the bytes and the new index. */
export function consumeBytes(b: Uint8Array, i: number): [Uint8Array, number] {
  const [n, j] = consumeSmallVarint(b, i);
  if (n > b.length - j) throw new DecodeError("truncated length-delimited field");
  return [b.subarray(j, j + n), j + n];
}

/** Skip the value of a field whose tag was just read. Returns the new index. */
export function skipField(b: Uint8Array, i: number, num: number, typ: number, depth = 0): number {
  switch (typ) {
    case VARINT:
      return consumeVarint(b, i)[1];
    case FIXED64:
      if (b.length - i < 8) throw new DecodeError("truncated fixed64");
      return i + 8;
    case FIXED32:
      if (b.length - i < 4) throw new DecodeError("truncated fixed32");
      return i + 4;
    case BYTES:
      return consumeBytes(b, i)[1];
    case START_GROUP: {
      if (depth >= MAX_DEPTH) throw new DecodeError("groups nest too deep");
      for (;;) {
        const [gnum, gtyp, j] = consumeTag(b, i);
        i = j;
        if (gtyp === END_GROUP) {
          if (gnum !== num) throw new DecodeError("mismatched group");
          return i;
        }
        i = skipField(b, i, gnum, gtyp, depth + 1);
      }
    }
    case END_GROUP:
      throw new DecodeError("mismatched group");
    default:
      throw new DecodeError("invalid wire type");
  }
}
