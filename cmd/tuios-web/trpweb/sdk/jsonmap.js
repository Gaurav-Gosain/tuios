import { messageType } from "./codec.js";
import { ENUMS } from "./messages.js";
import { fromBase64, toBase64 } from "./bytes.js";
const INT64 = new Set(["int64", "uint64", "sint64", "fixed64", "sfixed64"]);
const RANGES = {
    int32: [-(1n << 31n), (1n << 31n) - 1n],
    sint32: [-(1n << 31n), (1n << 31n) - 1n],
    sfixed32: [-(1n << 31n), (1n << 31n) - 1n],
    enum: [-(1n << 31n), (1n << 31n) - 1n],
    uint32: [0n, (1n << 32n) - 1n],
    fixed32: [0n, (1n << 32n) - 1n],
    int64: [-(1n << 63n), (1n << 63n) - 1n],
    sint64: [-(1n << 63n), (1n << 63n) - 1n],
    sfixed64: [-(1n << 63n), (1n << 63n) - 1n],
    uint64: [0n, (1n << 64n) - 1n],
    fixed64: [0n, (1n << 64n) - 1n],
};
function scalarToJSON(f, v) {
    const k = f.kind;
    if (INT64.has(k))
        return String(v);
    if (k === "bytes")
        return toBase64(v);
    if (k === "enum") {
        for (const [name, num] of Object.entries(ENUMS[f.typeName] ?? {})) {
            if (num === v)
                return name;
        }
        return v;
    }
    if (k === "double" || k === "float") {
        const n = v;
        if (Number.isNaN(n))
            return "NaN";
        if (n === Infinity)
            return "Infinity";
        if (n === -Infinity)
            return "-Infinity";
        return n;
    }
    if (k === "message")
        return toJSONOf(f.typeName, v);
    return v;
}
function isSet(f, v) {
    if (f.repeated)
        return v.length > 0;
    if (f.kind === "message")
        return v !== undefined && v !== null;
    if (f.kind === "bytes")
        return v.length > 0;
    if (f.kind === "double" || f.kind === "float")
        return v !== 0 || Object.is(v, -0);
    return v !== 0 && v !== 0n && v !== "" && v !== false;
}
export function toJSONOf(name, m) {
    const t = messageType(name);
    if (!t)
        throw new Error(`unknown message ${JSON.stringify(name)}`);
    const out = {};
    const o = m;
    for (const f of t.fields) {
        const v = o[f.prop];
        if (v === undefined || !isSet(f, v))
            continue;
        out[f.name] = f.repeated ? v.map((x) => scalarToJSON(f, x)) : scalarToJSON(f, v);
    }
    return out;
}
function intFromJSON(f, v) {
    let n;
    if (typeof v === "boolean")
        throw new Error(`${f.name}: a bool is not a number`);
    if (typeof v === "string") {
        const s = v.trim();
        if (!s || s !== v)
            throw new Error(`${f.name}: ${JSON.stringify(v)} is not a number`);
        if (/^-?\d+$/.test(s)) {
            n = BigInt(s);
        }
        else {
            const x = Number(s);
            if (!Number.isFinite(x) || !Number.isInteger(x))
                throw new Error(`${f.name}: ${JSON.stringify(v)} is not an integer`);
            n = BigInt(x);
        }
    }
    else if (typeof v === "number") {
        if (!Number.isInteger(v))
            throw new Error(`${f.name}: ${v} is not an integer`);
        n = BigInt(v);
    }
    else if (typeof v === "bigint") {
        n = v;
    }
    else {
        throw new Error(`${f.name}: ${JSON.stringify(v)} is not a number`);
    }
    const [lo, hi] = RANGES[f.kind];
    if (n < lo || n > hi)
        throw new Error(`${f.name}: ${n} is out of range`);
    return n;
}
function scalarFromJSON(f, v) {
    const k = f.kind;
    switch (k) {
        case "message":
            if (typeof v !== "object" || v === null || Array.isArray(v))
                throw new Error(`${f.name}: want an object`);
            return fromJSONOf(f.typeName, v);
        case "string":
            if (typeof v !== "string")
                throw new Error(`${f.name}: want a string`);
            return v;
        case "bytes":
            if (typeof v !== "string")
                throw new Error(`${f.name}: want base64 text`);
            return fromBase64(v);
        case "bool":
            if (typeof v !== "boolean")
                throw new Error(`${f.name}: want true or false`);
            return v;
        case "enum":
            if (typeof v === "string") {
                const vals = ENUMS[f.typeName] ?? {};
                if (!(v in vals))
                    throw new Error(`${f.name}: ${JSON.stringify(v)} is not a value of ${f.typeName}`);
                return vals[v];
            }
            return Number(intFromJSON(f, v));
        case "double":
        case "float":
            if (v === "NaN")
                return NaN;
            if (v === "Infinity")
                return Infinity;
            if (v === "-Infinity")
                return -Infinity;
            return Number(v);
        default: {
            const n = intFromJSON(f, v);
            return INT64.has(k) ? n : Number(n);
        }
    }
}
function jsonName(name) {
    return name.replace(/_([a-z0-9])/g, (_, c) => c.toUpperCase());
}
export function fromJSONOf(name, value) {
    const t = messageType(name);
    if (!t)
        throw new Error(`unknown message ${JSON.stringify(name)}`);
    if (typeof value !== "object" || value === null || Array.isArray(value))
        throw new Error(`${name}: want an object`);
    const m = t.create();
    const names = new Map();
    for (const f of t.fields) {
        names.set(f.name, f);
        names.set(jsonName(f.name), f);
    }
    const seen = new Set();
    for (const [key, v] of Object.entries(value)) {
        const f = names.get(key);
        if (!f)
            throw new Error(`${name}: unknown field ${JSON.stringify(key)}`);
        if (seen.has(f.name))
            throw new Error(`${name}: field ${f.name} given twice`);
        seen.add(f.name);
        if (v === null)
            continue;
        if (f.repeated) {
            if (!Array.isArray(v))
                throw new Error(`${name}.${f.name}: want a list`);
            m[f.prop] = v.map((x) => scalarFromJSON(f, x));
        }
        else {
            m[f.prop] = scalarFromJSON(f, v);
        }
    }
    return m;
}
