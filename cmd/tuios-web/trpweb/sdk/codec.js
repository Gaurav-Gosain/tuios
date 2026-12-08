import * as wire from "./wire.js";
import { DecodeError, Writer } from "./wire.js";
const VARINT_KINDS = new Set(["int32", "int64", "uint32", "uint64", "sint32", "sint64", "bool", "enum"]);
const FIXED64_KINDS = new Set(["fixed64", "sfixed64", "double"]);
const FIXED32_KINDS = new Set(["fixed32", "sfixed32", "float"]);
const BIG_KINDS = new Set(["int64", "uint64", "sint64", "fixed64", "sfixed64"]);
const registry = new Map();
export function messageType(name) {
    return registry.get(name);
}
export function messageNames() {
    return [...registry.keys()];
}
export function wireType(kind) {
    if (VARINT_KINDS.has(kind))
        return wire.VARINT;
    if (FIXED64_KINDS.has(kind))
        return wire.FIXED64;
    if (FIXED32_KINDS.has(kind))
        return wire.FIXED32;
    return wire.BYTES;
}
export function isBigKind(kind) {
    return BIG_KINDS.has(kind);
}
export function defaultValue(f) {
    if (f.repeated)
        return [];
    switch (f.kind) {
        case "message":
            return undefined;
        case "string":
            return "";
        case "bytes":
            return new Uint8Array(0);
        case "bool":
            return false;
        default:
            return BIG_KINDS.has(f.kind) ? 0n : 0;
    }
}
function isDefault(f, v) {
    if (f.repeated)
        return v.length === 0;
    switch (f.kind) {
        case "message":
            return v === undefined || v === null;
        case "string":
            return v === "";
        case "bytes":
            return v.length === 0;
        case "bool":
            return v === false;
        case "double":
        case "float":
            return v === 0 && !Object.is(v, -0);
        default:
            return v === 0 || v === 0n;
    }
}
const MASK64 = (1n << 64n) - 1n;
function toVarint(kind, v) {
    switch (kind) {
        case "bool":
            return v ? 1 : 0;
        case "uint32":
            return v >>> 0;
        case "sint32": {
            const n = v | 0;
            return ((n << 1) ^ (n >> 31)) >>> 0;
        }
        case "sint64": {
            const n = BigInt.asIntN(64, v);
            return ((n << 1n) ^ (n >> 63n)) & MASK64;
        }
        case "int32":
        case "enum": {
            const n = v | 0;
            return n >= 0 ? n : BigInt.asUintN(64, BigInt(n));
        }
        default:
            return BigInt.asUintN(64, v);
    }
}
function fromVarint(kind, v) {
    switch (kind) {
        case "bool":
            return v !== 0n;
        case "int32":
        case "enum":
            return Number(BigInt.asIntN(32, v));
        case "uint32":
            return Number(v & 0xffffffffn);
        case "sint32": {
            const x = Number(v & 0xffffffffn);
            return (x >>> 1) ^ -(x & 1);
        }
        case "sint64":
            return (v >> 1n) ^ -(v & 1n);
        case "int64":
            return BigInt.asIntN(64, v);
        default:
            return v;
    }
}
function readFixed(kind, b, i) {
    const dv = new DataView(b.buffer, b.byteOffset + i, FIXED64_KINDS.has(kind) ? 8 : 4);
    switch (kind) {
        case "fixed64":
            return dv.getBigUint64(0, true);
        case "sfixed64":
            return dv.getBigInt64(0, true);
        case "double":
            return dv.getFloat64(0, true);
        case "fixed32":
            return dv.getUint32(0, true);
        case "sfixed32":
            return dv.getInt32(0, true);
        default:
            return dv.getFloat32(0, true);
    }
}
function writeFixed(w, kind, v) {
    const size = FIXED64_KINDS.has(kind) ? 8 : 4;
    const b = new Uint8Array(size);
    const dv = new DataView(b.buffer);
    switch (kind) {
        case "fixed64":
            dv.setBigUint64(0, BigInt.asUintN(64, v), true);
            break;
        case "sfixed64":
            dv.setBigInt64(0, BigInt.asIntN(64, v), true);
            break;
        case "double":
            dv.setFloat64(0, v, true);
            break;
        case "fixed32":
            dv.setUint32(0, v >>> 0, true);
            break;
        case "sfixed32":
            dv.setInt32(0, v | 0, true);
            break;
        default:
            dv.setFloat32(0, v, true);
    }
    w.bytes(b);
}
const utf8 = new TextEncoder();
const utf8Strict = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
function appendOne(w, f, v) {
    const wt = wireType(f.kind);
    w.varint((f.number << 3) | wt);
    if (wt === wire.VARINT) {
        w.varint(toVarint(f.kind, v));
    }
    else if (wt === wire.FIXED32 || wt === wire.FIXED64) {
        writeFixed(w, f.kind, v);
    }
    else {
        let data;
        if (f.kind === "string")
            data = utf8.encode(v);
        else if (f.kind === "bytes")
            data = v;
        else
            data = lookup(f.typeName).encode(v);
        w.varint(data.length);
        w.bytes(data);
    }
}
function appendMessage(w, fields, m) {
    for (const f of fields) {
        const v = m[f.prop];
        if (v === undefined || isDefault(f, v))
            continue;
        if (!f.repeated) {
            appendOne(w, f, v);
            continue;
        }
        const list = v;
        const wt = wireType(f.kind);
        if (wt === wire.BYTES) {
            for (const x of list)
                appendOne(w, f, x);
            continue;
        }
        const packed = new Writer();
        for (const x of list) {
            if (wt === wire.VARINT)
                packed.varint(toVarint(f.kind, x));
            else
                writeFixed(packed, f.kind, x);
        }
        w.varint((f.number << 3) | wire.BYTES);
        w.varint(packed.len);
        w.bytes(packed.buf.subarray(0, packed.len));
    }
}
function lookup(name) {
    const t = registry.get(name);
    if (!t)
        throw new Error(`unknown message ${name}`);
    return t;
}
function merge(t, byNum, m, b, depth) {
    if (depth > wire.MAX_DEPTH)
        throw new DecodeError("messages nest too deep");
    let i = 0;
    const n = b.length;
    while (i < n) {
        const [num, typ, j] = wire.consumeTag(b, i);
        i = j;
        const f = byNum.get(num);
        if (!f) {
            i = wire.skipField(b, i, num, typ);
            continue;
        }
        const wt = wireType(f.kind);
        const packed = f.repeated && typ === wire.BYTES && wt !== wire.BYTES;
        if (typ !== wt && !packed) {
            i = wire.skipField(b, i, num, typ);
            continue;
        }
        if (packed) {
            const [raw, k] = wire.consumeBytes(b, i);
            i = k;
            const list = m[f.prop];
            let p = 0;
            while (p < raw.length) {
                if (wt === wire.VARINT) {
                    const [v, q] = wire.consumeVarint(raw, p);
                    list.push(fromVarint(f.kind, v));
                    p = q;
                }
                else {
                    const size = wt === wire.FIXED64 ? 8 : 4;
                    if (raw.length - p < size)
                        throw new DecodeError("truncated packed field");
                    list.push(readFixed(f.kind, raw, p));
                    p += size;
                }
            }
            continue;
        }
        let val;
        if (wt === wire.VARINT) {
            const [v, k] = wire.consumeVarint(b, i);
            i = k;
            val = fromVarint(f.kind, v);
        }
        else if (wt === wire.FIXED32 || wt === wire.FIXED64) {
            const size = wt === wire.FIXED64 ? 8 : 4;
            if (n - i < size)
                throw new DecodeError("truncated fixed field");
            val = readFixed(f.kind, b, i);
            i += size;
        }
        else {
            const [raw, k] = wire.consumeBytes(b, i);
            i = k;
            if (f.kind === "string") {
                try {
                    val = utf8Strict.decode(raw);
                }
                catch {
                    throw new DecodeError("string field holds invalid UTF-8");
                }
            }
            else if (f.kind === "bytes") {
                val = raw.slice();
            }
            else {
                const sub = lookup(f.typeName);
                const cur = f.repeated ? undefined : m[f.prop];
                const target = cur ?? sub.create();
                merge(sub, sub.byNum, target, raw, depth + 1);
                val = target;
            }
        }
        if (f.repeated)
            m[f.prop].push(val);
        else
            m[f.prop] = val;
    }
    void t;
}
export function defineMessage(name, frameType, fields) {
    const byNum = new Map(fields.map((f) => [f.number, f]));
    const t = {
        name,
        frameType,
        fields,
        byNum,
        create(init) {
            const m = {};
            for (const f of fields)
                m[f.prop] = defaultValue(f);
            if (init) {
                for (const [k, v] of Object.entries(init)) {
                    if (v !== undefined)
                        m[k] = v;
                }
            }
            return m;
        },
        encode(m) {
            const w = new Writer();
            appendMessage(w, fields, m);
            return w.finish();
        },
        decode(b) {
            const m = t.create();
            merge(t, byNum, m, b, 0);
            return m;
        },
    };
    registry.set(name, t);
    return t;
}
export function field(number, name, prop, kind, repeated = false, typeName = "") {
    return { number, name, prop, kind, repeated, typeName };
}
