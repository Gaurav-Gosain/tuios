// A table-driven protobuf codec for the TRP messages.
//
// Each message of messages.ts lists its fields. encode writes the canonical
// form that section 3.3 of the spec asks for: fields in number order, proto3
// defaults left out, a set message field written even when it is empty.
// decode reads any valid protobuf input: fields in any order, a field more
// than once, unknown fields of every wire type, and known fields with the
// wrong wire type, which it skips as unknown.

import * as wire from "./wire.ts";
import { DecodeError, Writer } from "./wire.ts";

export type Kind =
  | "double" | "float"
  | "int32" | "int64" | "uint32" | "uint64" | "sint32" | "sint64"
  | "fixed32" | "fixed64" | "sfixed32" | "sfixed64"
  | "bool" | "string" | "bytes" | "enum" | "message";

/** One field of a message. */
export interface Field {
  /** The field number. */
  readonly number: number;
  /** The field name in the schema, such as resume_token. */
  readonly name: string;
  /** The property of the TypeScript object, such as resumeToken. */
  readonly prop: string;
  readonly kind: Kind;
  readonly repeated: boolean;
  /** The message or enum name for kind message or enum. */
  readonly typeName: string;
}

/** A message of the schema: its fields, and the functions that build, encode and decode it. */
export interface MessageType<T> {
  readonly name: string;
  /** The frame type that carries the message, or undefined. */
  readonly frameType: number | undefined;
  readonly fields: readonly Field[];
  /** A new message with every field at its default, then the fields of init. */
  create(init?: Partial<T>): T;
  /** The canonical bytes of m. */
  encode(m: T): Uint8Array;
  /** Decode b. Throws DecodeError on malformed bytes. */
  decode(b: Uint8Array): T;
}

type Obj = Record<string, unknown>;

const VARINT_KINDS = new Set<Kind>(["int32", "int64", "uint32", "uint64", "sint32", "sint64", "bool", "enum"]);
const FIXED64_KINDS = new Set<Kind>(["fixed64", "sfixed64", "double"]);
const FIXED32_KINDS = new Set<Kind>(["fixed32", "sfixed32", "float"]);
const BIG_KINDS = new Set<Kind>(["int64", "uint64", "sint64", "fixed64", "sfixed64"]);

const registry = new Map<string, MessageType<unknown>>();

/** Every message of the schema, by name. */
export function messageType(name: string): MessageType<unknown> | undefined {
  return registry.get(name);
}

/** The names of every message of the schema. */
export function messageNames(): string[] {
  return [...registry.keys()];
}

export function wireType(kind: Kind): number {
  if (VARINT_KINDS.has(kind)) return wire.VARINT;
  if (FIXED64_KINDS.has(kind)) return wire.FIXED64;
  if (FIXED32_KINDS.has(kind)) return wire.FIXED32;
  return wire.BYTES;
}

/** True for the kinds that hold a bigint: the 64-bit integers. */
export function isBigKind(kind: Kind): boolean {
  return BIG_KINDS.has(kind);
}

export function defaultValue(f: Field): unknown {
  if (f.repeated) return [];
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

function isDefault(f: Field, v: unknown): boolean {
  if (f.repeated) return (v as unknown[]).length === 0;
  switch (f.kind) {
    case "message":
      return v === undefined || v === null;
    case "string":
      return v === "";
    case "bytes":
      return (v as Uint8Array).length === 0;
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

function toVarint(kind: Kind, v: unknown): bigint | number {
  switch (kind) {
    case "bool":
      return v ? 1 : 0;
    case "uint32":
      return (v as number) >>> 0;
    case "sint32": {
      const n = (v as number) | 0;
      return ((n << 1) ^ (n >> 31)) >>> 0;
    }
    case "sint64": {
      const n = BigInt.asIntN(64, v as bigint);
      return ((n << 1n) ^ (n >> 63n)) & MASK64;
    }
    case "int32":
    case "enum": {
      const n = (v as number) | 0;
      return n >= 0 ? n : BigInt.asUintN(64, BigInt(n));
    }
    default:
      return BigInt.asUintN(64, v as bigint);
  }
}

function fromVarint(kind: Kind, v: bigint): unknown {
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

function readFixed(kind: Kind, b: Uint8Array, i: number): unknown {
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

function writeFixed(w: Writer, kind: Kind, v: unknown): void {
  const size = FIXED64_KINDS.has(kind) ? 8 : 4;
  const b = new Uint8Array(size);
  const dv = new DataView(b.buffer);
  switch (kind) {
    case "fixed64":
      dv.setBigUint64(0, BigInt.asUintN(64, v as bigint), true);
      break;
    case "sfixed64":
      dv.setBigInt64(0, BigInt.asIntN(64, v as bigint), true);
      break;
    case "double":
      dv.setFloat64(0, v as number, true);
      break;
    case "fixed32":
      dv.setUint32(0, (v as number) >>> 0, true);
      break;
    case "sfixed32":
      dv.setInt32(0, (v as number) | 0, true);
      break;
    default:
      dv.setFloat32(0, v as number, true);
  }
  w.bytes(b);
}

const utf8 = new TextEncoder();
const utf8Strict = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });

function appendOne(w: Writer, f: Field, v: unknown): void {
  const wt = wireType(f.kind);
  w.varint((f.number << 3) | wt);
  if (wt === wire.VARINT) {
    w.varint(toVarint(f.kind, v));
  } else if (wt === wire.FIXED32 || wt === wire.FIXED64) {
    writeFixed(w, f.kind, v);
  } else {
    let data: Uint8Array;
    if (f.kind === "string") data = utf8.encode(v as string);
    else if (f.kind === "bytes") data = v as Uint8Array;
    else data = lookup(f.typeName).encode(v);
    w.varint(data.length);
    w.bytes(data);
  }
}

function appendMessage(w: Writer, fields: readonly Field[], m: Obj): void {
  for (const f of fields) {
    const v = m[f.prop];
    if (v === undefined || isDefault(f, v)) continue;
    if (!f.repeated) {
      appendOne(w, f, v);
      continue;
    }
    const list = v as unknown[];
    const wt = wireType(f.kind);
    if (wt === wire.BYTES) {
      for (const x of list) appendOne(w, f, x);
      continue;
    }
    const packed = new Writer();
    for (const x of list) {
      if (wt === wire.VARINT) packed.varint(toVarint(f.kind, x));
      else writeFixed(packed, f.kind, x);
    }
    w.varint((f.number << 3) | wire.BYTES);
    w.varint(packed.len);
    w.bytes(packed.buf.subarray(0, packed.len));
  }
}

function lookup(name: string): MessageType<unknown> {
  const t = registry.get(name);
  if (!t) throw new Error(`unknown message ${name}`);
  return t;
}

function merge(t: MessageType<unknown>, byNum: Map<number, Field>, m: Obj, b: Uint8Array, depth: number): void {
  if (depth > wire.MAX_DEPTH) throw new DecodeError("messages nest too deep");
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
      const list = m[f.prop] as unknown[];
      let p = 0;
      while (p < raw.length) {
        if (wt === wire.VARINT) {
          const [v, q] = wire.consumeVarint(raw, p);
          list.push(fromVarint(f.kind, v));
          p = q;
        } else {
          const size = wt === wire.FIXED64 ? 8 : 4;
          if (raw.length - p < size) throw new DecodeError("truncated packed field");
          list.push(readFixed(f.kind, raw, p));
          p += size;
        }
      }
      continue;
    }
    let val: unknown;
    if (wt === wire.VARINT) {
      const [v, k] = wire.consumeVarint(b, i);
      i = k;
      val = fromVarint(f.kind, v);
    } else if (wt === wire.FIXED32 || wt === wire.FIXED64) {
      const size = wt === wire.FIXED64 ? 8 : 4;
      if (n - i < size) throw new DecodeError("truncated fixed field");
      val = readFixed(f.kind, b, i);
      i += size;
    } else {
      const [raw, k] = wire.consumeBytes(b, i);
      i = k;
      if (f.kind === "string") {
        try {
          val = utf8Strict.decode(raw);
        } catch {
          throw new DecodeError("string field holds invalid UTF-8");
        }
      } else if (f.kind === "bytes") {
        val = raw.slice();
      } else {
        const sub = lookup(f.typeName) as Impl;
        const cur = f.repeated ? undefined : (m[f.prop] as Obj | undefined);
        const target = cur ?? (sub.create() as Obj);
        merge(sub, sub.byNum, target, raw, depth + 1);
        val = target;
      }
    }
    if (f.repeated) (m[f.prop] as unknown[]).push(val);
    else m[f.prop] = val;
  }
  void t;
}

interface Impl extends MessageType<unknown> {
  readonly byNum: Map<number, Field>;
}

/** Define a message of the schema. messages.ts calls it for each message. */
export function defineMessage<T>(name: string, frameType: number | undefined, fields: readonly Field[]): MessageType<T> {
  const byNum = new Map(fields.map((f) => [f.number, f]));
  const t: Impl = {
    name,
    frameType,
    fields,
    byNum,
    create(init?: Partial<unknown>): unknown {
      const m: Obj = {};
      for (const f of fields) m[f.prop] = defaultValue(f);
      if (init) {
        for (const [k, v] of Object.entries(init as Obj)) {
          if (v !== undefined) m[k] = v;
        }
      }
      return m;
    },
    encode(m: unknown): Uint8Array {
      const w = new Writer();
      appendMessage(w, fields, m as Obj);
      return w.finish();
    },
    decode(b: Uint8Array): unknown {
      const m = t.create() as Obj;
      merge(t, byNum, m, b, 0);
      return m;
    },
  };
  registry.set(name, t);
  return t as unknown as MessageType<T>;
}

/** Build a field. Generated code uses it. */
export function field(number: number, name: string, prop: string, kind: Kind, repeated = false, typeName = ""): Field {
  return { number, name, prop, kind, repeated, typeName };
}
