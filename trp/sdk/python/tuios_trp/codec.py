"""Table-driven protobuf codec for the TRP messages.

Each message class in messages.py lists its fields in FIELDS. Message.encode
writes the canonical form that section 3.3 of the spec asks for: fields in
number order, proto3 defaults left out, a set message field written even when
it is empty. Message.decode reads any valid protobuf input: fields in any
order, a field more than once, unknown fields of every wire type, and known
fields with the wrong wire type, which it skips as unknown.
"""

from __future__ import annotations

import struct
from typing import Any, ClassVar, NamedTuple, TypeVar

from . import wire
from .wire import DecodeError

M = TypeVar("M", bound="Message")

_VARINT_KINDS = {"int32", "int64", "uint32", "uint64", "sint32", "sint64", "bool", "enum"}
_FIXED64_KINDS = {"fixed64", "sfixed64", "double"}
_FIXED32_KINDS = {"fixed32", "sfixed32", "float"}
_LEN_KINDS = {"string", "bytes", "message"}


class Field(NamedTuple):
    number: int
    name: str
    kind: str
    repeated: bool
    type_name: str
    attr: str


def wire_type(kind: str) -> int:
    if kind in _VARINT_KINDS:
        return wire.VARINT
    if kind in _FIXED64_KINDS:
        return wire.FIXED64
    if kind in _FIXED32_KINDS:
        return wire.FIXED32
    return wire.BYTES


def _signed(v: int, bits: int) -> int:
    v &= (1 << bits) - 1
    return v - (1 << bits) if v >> (bits - 1) else v


def _from_varint(kind: str, v: int) -> Any:
    if kind == "bool":
        return v != 0
    if kind in ("int32", "enum"):
        return _signed(v, 32)
    if kind == "int64":
        return _signed(v, 64)
    if kind == "uint32":
        return v & 0xFFFFFFFF
    if kind == "sint32":
        v &= 0xFFFFFFFF
        return (v >> 1) ^ -(v & 1)
    if kind == "sint64":
        return (v >> 1) ^ -(v & 1)
    return v


def _to_varint(kind: str, v: Any) -> int:
    if kind == "bool":
        return 1 if v else 0
    if kind == "sint32":
        v = int(v)
        return ((v << 1) ^ (v >> 31)) & 0xFFFFFFFF
    if kind == "sint64":
        v = int(v)
        return ((v << 1) ^ (v >> 63)) & 0xFFFFFFFFFFFFFFFF
    if kind == "uint32":
        return int(v) & 0xFFFFFFFF
    return int(v) & 0xFFFFFFFFFFFFFFFF


def _fixed(kind: str, raw: bytes) -> Any:
    fmt = {"fixed64": "<Q", "sfixed64": "<q", "double": "<d", "fixed32": "<I", "sfixed32": "<i", "float": "<f"}[kind]
    return struct.unpack(fmt, raw)[0]


def _pack_fixed(kind: str, v: Any) -> bytes:
    fmt = {"fixed64": "<Q", "sfixed64": "<q", "double": "<d", "fixed32": "<I", "sfixed32": "<i", "float": "<f"}[kind]
    return struct.pack(fmt, v)


def _is_default(f: Field, v: Any) -> bool:
    if f.repeated:
        return not v
    if f.kind == "message":
        return v is None
    if f.kind in ("double", "float"):
        return v == 0 and str(v)[0] != "-"
    return not v


class Message:
    """Base of every generated message class."""

    __slots__ = ()
    NAME: ClassVar[str] = ""
    FRAME_TYPE: ClassVar[int | None] = None
    FIELDS: ClassVar[tuple[Field, ...]] = ()

    def encode(self) -> bytes:
        out = bytearray()
        self._append(out)
        return bytes(out)

    def _append(self, out: bytearray) -> None:
        for f in self.FIELDS:
            v = getattr(self, f.attr)
            if _is_default(f, v):
                continue
            if f.repeated:
                if f.kind in _VARINT_KINDS | _FIXED32_KINDS | _FIXED64_KINDS:
                    packed = bytearray()
                    for x in v:
                        if f.kind in _VARINT_KINDS:
                            wire.append_varint(packed, _to_varint(f.kind, x))
                        else:
                            packed += _pack_fixed(f.kind, x)
                    wire.append_varint(out, (f.number << 3) | wire.BYTES)
                    wire.append_varint(out, len(packed))
                    out += packed
                else:
                    for x in v:
                        self._append_one(out, f, x)
            else:
                self._append_one(out, f, v)

    @staticmethod
    def _append_one(out: bytearray, f: Field, v: Any) -> None:
        wt = wire_type(f.kind)
        wire.append_varint(out, (f.number << 3) | wt)
        if wt == wire.VARINT:
            wire.append_varint(out, _to_varint(f.kind, v))
        elif wt in (wire.FIXED32, wire.FIXED64):
            out += _pack_fixed(f.kind, v)
        else:
            if f.kind == "string":
                data = v.encode("utf-8")
            elif f.kind == "bytes":
                data = bytes(v)
            else:
                data = v.encode()
            wire.append_varint(out, len(data))
            out += data

    @classmethod
    def decode(cls: type[M], data: bytes | bytearray | memoryview) -> M:
        """Decode data. Raises DecodeError on malformed bytes."""
        m = cls()
        m._merge(memoryview(bytes(data)), 0)
        return m

    def _merge(self, b: memoryview, depth: int) -> None:
        if depth > wire.MAX_DEPTH:
            raise DecodeError("messages nest too deep")
        by_num = _field_index(type(self))
        i = 0
        n = len(b)
        while i < n:
            num, typ, i = wire.consume_tag(b, i)
            f = by_num.get(num)
            if f is None:
                i = wire.skip_field(b, i, num, typ)
                continue
            wt = wire_type(f.kind)
            packed = f.repeated and typ == wire.BYTES and wt != wire.BYTES
            if typ != wt and not packed:
                i = wire.skip_field(b, i, num, typ)
                continue
            if packed:
                raw, i = wire.consume_bytes(b, i)
                lst = getattr(self, f.attr)
                j = 0
                while j < len(raw):
                    if wt == wire.VARINT:
                        v, j = wire.consume_varint(raw, j)
                        lst.append(_from_varint(f.kind, v))
                    else:
                        size = 8 if wt == wire.FIXED64 else 4
                        if len(raw) - j < size:
                            raise DecodeError("truncated packed field")
                        lst.append(_fixed(f.kind, raw[j : j + size]))
                        j += size
                continue
            if wt == wire.VARINT:
                v, i = wire.consume_varint(b, i)
                val: Any = _from_varint(f.kind, v)
            elif wt in (wire.FIXED32, wire.FIXED64):
                size = 8 if wt == wire.FIXED64 else 4
                if n - i < size:
                    raise DecodeError("truncated fixed field")
                val = _fixed(f.kind, bytes(b[i : i + size]))
                i += size
            else:
                raw, i = wire.consume_bytes(b, i)
                if f.kind == "string":
                    try:
                        val = raw.decode("utf-8")
                    except UnicodeDecodeError:
                        raise DecodeError("string field holds invalid UTF-8") from None
                elif f.kind == "bytes":
                    val = raw
                else:
                    sub_cls = _message_class(f.type_name)
                    if f.repeated:
                        val = sub_cls()
                        val._merge(memoryview(raw), depth + 1)
                    else:
                        cur = getattr(self, f.attr)
                        if cur is None:
                            cur = sub_cls()
                        cur._merge(memoryview(raw), depth + 1)
                        val = cur
            if f.repeated:
                getattr(self, f.attr).append(val)
            else:
                setattr(self, f.attr, val)


_INDEX: dict[type, dict[int, Field]] = {}


def _field_index(cls: type) -> dict[int, Field]:
    idx = _INDEX.get(cls)
    if idx is None:
        idx = {f.number: f for f in cls.FIELDS}
        _INDEX[cls] = idx
    return idx


def _message_class(name: str) -> type[Message]:
    from .messages import MESSAGES

    return MESSAGES[name]
