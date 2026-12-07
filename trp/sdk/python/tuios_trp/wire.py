"""Protobuf wire format primitives for TRP.

The rules follow the Go package tuios.dev/trp/wire: varints are at most ten
bytes, field number 0 and numbers above 2**29-1 are refused, wire types 6 and
7 are refused, and a group is skipped only when its end tag matches.
"""

from __future__ import annotations

VARINT = 0
FIXED64 = 1
BYTES = 2
START_GROUP = 3
END_GROUP = 4
FIXED32 = 5

MAX_FIELD_NUMBER = (1 << 29) - 1
MAX_DEPTH = 100


class DecodeError(ValueError):
    """Malformed protobuf bytes."""


def append_varint(out: bytearray, v: int) -> None:
    v &= 0xFFFFFFFFFFFFFFFF
    while v >= 0x80:
        out.append((v & 0x7F) | 0x80)
        v >>= 7
    out.append(v)


def varint_bytes(v: int) -> bytes:
    out = bytearray()
    append_varint(out, v)
    return bytes(out)


def consume_varint(b: bytes | memoryview, i: int) -> tuple[int, int]:
    """Read a varint at b[i:]. Returns the value and the new index."""
    v = 0
    shift = 0
    n = len(b)
    for k in range(10):
        if i >= n:
            raise DecodeError("truncated varint")
        c = b[i]
        i += 1
        if k == 9 and c > 1:
            raise DecodeError("varint overflows 64 bits")
        v |= (c & 0x7F) << shift
        if c < 0x80:
            return v, i
        shift += 7
    raise DecodeError("varint overflows 64 bits")


def consume_tag(b: bytes | memoryview, i: int) -> tuple[int, int, int]:
    """Read a field tag. Returns the field number, the wire type and the new index."""
    v, i = consume_varint(b, i)
    num = v >> 3
    typ = v & 7
    if num == 0 or num > MAX_FIELD_NUMBER:
        raise DecodeError("invalid field number")
    if typ > 5:
        raise DecodeError("invalid wire type")
    return num, typ, i


def consume_bytes(b: bytes | memoryview, i: int) -> tuple[bytes, int]:
    n, i = consume_varint(b, i)
    if n > len(b) - i:
        raise DecodeError("truncated length-delimited field")
    return bytes(b[i : i + n]), i + n


def skip_field(b: bytes | memoryview, i: int, num: int, typ: int, depth: int = 0) -> int:
    """Skip the value of a field whose tag was just read. Returns the new index."""
    if typ == VARINT:
        return consume_varint(b, i)[1]
    if typ == FIXED64:
        if len(b) - i < 8:
            raise DecodeError("truncated fixed64")
        return i + 8
    if typ == FIXED32:
        if len(b) - i < 4:
            raise DecodeError("truncated fixed32")
        return i + 4
    if typ == BYTES:
        return consume_bytes(b, i)[1]
    if typ == START_GROUP:
        if depth >= MAX_DEPTH:
            raise DecodeError("groups nest too deep")
        while True:
            gnum, gtyp, i = consume_tag(b, i)
            if gtyp == END_GROUP:
                if gnum != num:
                    raise DecodeError("mismatched group")
                return i
            i = skip_field(b, i, gnum, gtyp, depth + 1)
    if typ == END_GROUP:
        raise DecodeError("mismatched group")
    raise DecodeError("invalid wire type")
