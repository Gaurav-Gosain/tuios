export const VARINT = 0;
export const FIXED64 = 1;
export const BYTES = 2;
export const START_GROUP = 3;
export const END_GROUP = 4;
export const FIXED32 = 5;
export const MAX_FIELD_NUMBER = (1 << 29) - 1;
export const MAX_DEPTH = 100;
export class DecodeError extends Error {
    constructor(message) {
        super(message);
        this.name = "DecodeError";
    }
}
const MASK64 = (1n << 64n) - 1n;
export class Writer {
    buf;
    len = 0;
    constructor(size = 64) {
        this.buf = new Uint8Array(size);
    }
    grow(n) {
        if (this.len + n <= this.buf.length)
            return;
        let size = this.buf.length * 2;
        while (size < this.len + n)
            size *= 2;
        const b = new Uint8Array(size);
        b.set(this.buf.subarray(0, this.len));
        this.buf = b;
    }
    byte(b) {
        this.grow(1);
        this.buf[this.len++] = b;
    }
    bytes(b) {
        this.grow(b.length);
        this.buf.set(b, this.len);
        this.len += b.length;
    }
    varint(v) {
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
    finish() {
        return this.buf.slice(0, this.len);
    }
}
export function varintBytes(v) {
    const w = new Writer(10);
    w.varint(v);
    return w.finish();
}
export function consumeVarint(b, i) {
    let lo = 0;
    for (let k = 0; k < 4; k++) {
        if (i >= b.length)
            throw new DecodeError("truncated varint");
        const c = b[i++];
        lo |= (c & 0x7f) << (7 * k);
        if (c < 0x80)
            return [BigInt(lo >>> 0), i];
    }
    let v = BigInt(lo >>> 0);
    let shift = 28n;
    for (let k = 4; k < 10; k++) {
        if (i >= b.length)
            throw new DecodeError("truncated varint");
        const c = b[i++];
        if (k === 9 && c > 1)
            throw new DecodeError("varint overflows 64 bits");
        v |= BigInt(c & 0x7f) << shift;
        if (c < 0x80)
            return [v, i];
        shift += 7n;
    }
    throw new DecodeError("varint overflows 64 bits");
}
export function consumeSmallVarint(b, i) {
    const [v, j] = consumeVarint(b, i);
    if (v > BigInt(Number.MAX_SAFE_INTEGER))
        throw new DecodeError("length is too large");
    return [Number(v), j];
}
export function consumeTag(b, i) {
    const [v, j] = consumeVarint(b, i);
    const num = v >> 3n;
    const typ = Number(v & 7n);
    if (num === 0n || num > BigInt(MAX_FIELD_NUMBER))
        throw new DecodeError("invalid field number");
    if (typ > 5)
        throw new DecodeError("invalid wire type");
    return [Number(num), typ, j];
}
export function consumeBytes(b, i) {
    const [n, j] = consumeSmallVarint(b, i);
    if (n > b.length - j)
        throw new DecodeError("truncated length-delimited field");
    return [b.subarray(j, j + n), j + n];
}
export function skipField(b, i, num, typ, depth = 0) {
    switch (typ) {
        case VARINT:
            return consumeVarint(b, i)[1];
        case FIXED64:
            if (b.length - i < 8)
                throw new DecodeError("truncated fixed64");
            return i + 8;
        case FIXED32:
            if (b.length - i < 4)
                throw new DecodeError("truncated fixed32");
            return i + 4;
        case BYTES:
            return consumeBytes(b, i)[1];
        case START_GROUP: {
            if (depth >= MAX_DEPTH)
                throw new DecodeError("groups nest too deep");
            for (;;) {
                const [gnum, gtyp, j] = consumeTag(b, i);
                i = j;
                if (gtyp === END_GROUP) {
                    if (gnum !== num)
                        throw new DecodeError("mismatched group");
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
