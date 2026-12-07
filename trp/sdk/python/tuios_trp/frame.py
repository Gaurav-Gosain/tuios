"""TRP frames (section 3 of docs/protocol/TRP.md).

A frame is a varint type, a varint length and the body. Both varints must be
in their shortest form, and a body is at most 1 MiB.
"""

from __future__ import annotations

import asyncio
from enum import IntEnum
from typing import NamedTuple

from . import wire
from .wire import DecodeError

MAX_SIZE = 1 << 20


class FrameError(ValueError):
    """A malformed frame or frame header."""


class FrameTruncated(FrameError):
    """The bytes end inside a frame."""


class Type(IntEnum):
    STREAM_OPEN = 0x01
    ERROR = 0x02
    PING = 0x03
    PONG = 0x04
    HELLO = 0x08
    WELCOME = 0x09
    AUTH = 0x0A
    AUTH_RESULT = 0x0B
    VERB = 0x10
    VERB_RESULT = 0x11
    EVENT = 0x12
    ATTACH = 0x13
    PANE_OUTPUT_HEADER = 0x20
    PANE_OUTPUT = 0x21
    PANE_STATE = 0x22
    PANE_STATE_ACK = 0x23
    INPUT = 0x24
    INPUT_ACK = 0x25
    PRESENCE = 0x26
    IMAGE_BEGIN = 0x30
    IMAGE_CHUNK = 0x31
    IMAGE_REF = 0x32
    IMAGE_HAVE = 0x33
    TRANSFER_OFFER = 0x38
    TRANSFER_ACCEPT = 0x39
    TRANSFER_CHUNK = 0x3A
    TRANSFER_END = 0x3B
    AGENT = 0x40


class Family(IntEnum):
    CONTROL = 1
    EVENTS = 2
    PANE_OUTPUT = 3
    INPUT = 4
    GRAPHICS = 5
    TRANSFER = 6
    FORWARD = 7
    ATTACH = 8
    DAEMON = 9
    PANE_STATE = 10


class Frame(NamedTuple):
    type: int
    body: bytes


def _header_varint(b: bytes | memoryview, i: int) -> tuple[int, int]:
    try:
        v, j = wire.consume_varint(b, i)
    except DecodeError as e:
        if "truncated" in str(e):
            raise FrameTruncated("the bytes end inside a frame header") from None
        raise FrameError(str(e)) from None
    if j - i != len(wire.varint_bytes(v)):
        raise FrameError("a frame header varint is longer than its shortest form")
    return v, j


def parse(b: bytes | memoryview) -> tuple[Frame, bytes]:
    """Split the first frame off b. Returns the frame and the rest."""
    typ, i = _header_varint(b, 0)
    n, i = _header_varint(b, i)
    if n > MAX_SIZE:
        raise FrameError(f"a frame body of {n} bytes is over the 1 MiB limit")
    if len(b) - i < n:
        raise FrameTruncated("the bytes end inside a frame body")
    return Frame(typ, bytes(b[i : i + n])), bytes(b[i + n :])


def encode(typ: int, body: bytes = b"") -> bytes:
    """Return the bytes of one frame."""
    if len(body) > MAX_SIZE:
        raise FrameError(f"a frame body of {len(body)} bytes is over the 1 MiB limit")
    return wire.varint_bytes(typ) + wire.varint_bytes(len(body)) + bytes(body)


async def _read_varint(r: asyncio.StreamReader, first: bool) -> int | None:
    raw = bytearray()
    while True:
        try:
            c = await r.readexactly(1)
        except asyncio.IncompleteReadError:
            if first and not raw:
                return None
            raise FrameTruncated("the stream ends inside a frame header") from None
        raw += c
        if c[0] < 0x80:
            break
        if len(raw) >= 10:
            break
    v, _ = _header_varint(bytes(raw), 0)
    return v


async def read(r: asyncio.StreamReader) -> Frame | None:
    """Read one frame from r. Returns None at a clean end of the stream."""
    typ = await _read_varint(r, True)
    if typ is None:
        return None
    n = await _read_varint(r, False)
    assert n is not None
    if n > MAX_SIZE:
        raise FrameError(f"a frame body of {n} bytes is over the 1 MiB limit")
    try:
        body = await r.readexactly(n)
    except asyncio.IncompleteReadError:
        raise FrameTruncated("the stream ends inside a frame body") from None
    return Frame(typ, body)
