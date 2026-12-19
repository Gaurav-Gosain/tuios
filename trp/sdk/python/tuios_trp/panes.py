"""Pane output and input.

Two ways reach a pane:

- PaneStream runs the stream-pane verb of the daemon on a TRP daemon stream.
  It carries the output of one pane and takes input for it. This is the way
  that works with tuios version 1, for any pane.
- PaneOutput and InputStream are the pane-output and input streams of TRP
  (sections 7.1 and 7.4 of the spec). tuios opens pane-output streams inside
  the attach of a full client, so an SDK sees them only from a server that
  opens them on its own.
"""

from __future__ import annotations

import asyncio
import json
import struct
from collections import deque
from dataclasses import dataclass
from typing import Any

from . import frame
from .frame import Type
from .messages import Input, InputAck, PaneOutputHeader, StreamOpen

# stream-pane (docs/protocol-verbs.md): a type byte, a 4-byte big-endian
# length, then the payload.
MAX_STREAM_FRAME = 16 << 20
MAX_INPUT = 64 << 10


@dataclass
class Snapshot:
    """The whole pane: bytes that paint it on a fresh terminal of cols by rows."""

    seq: int
    cols: int
    rows: int
    data: bytes


@dataclass
class Output:
    """Output of the pane. seq is the offset after the last byte of data."""

    seq: int
    data: bytes


@dataclass
class Resize:
    seq: int
    cols: int
    rows: int


@dataclass
class StreamError:
    """The daemon refused a frame, or a lease ended. The stream goes on."""

    code: str
    message: str


@dataclass
class History:
    """The id of the first history row of the next Snapshot."""

    row_id: int


@dataclass
class Exit:
    """The stream ended: the program exited, the window closed, or the read was refused."""

    reason: str


@dataclass
class Unknown:
    type: int
    payload: bytes


PaneFrame = Snapshot | Output | Resize | StreamError | History | Exit | Unknown


class StreamRefused(Exception):
    """The daemon refused the stream-pane verb."""

    def __init__(self, message: str, error: Any = None):
        super().__init__(message)
        self.error = error


def _parse(t: int, p: bytes) -> PaneFrame:
    try:
        if t == ord("S"):
            seq, cols, rows = struct.unpack(">QHH", p[:12])
            return Snapshot(seq, cols, rows, p[12:])
        if t == ord("O"):
            (seq,) = struct.unpack(">Q", p[:8])
            return Output(seq, p[8:])
        if t == ord("R"):
            seq, cols, rows = struct.unpack(">QHH", p[:12])
            return Resize(seq, cols, rows)
        if t == ord("H"):
            (rid,) = struct.unpack(">Q", p[:8])
            return History(rid)
    except struct.error:
        raise ValueError(f"stream-pane frame {chr(t)!r} is too short") from None
    if t == ord("E"):
        try:
            v = json.loads(p)
        except ValueError:
            v = {}
        return StreamError(str(v.get("code", "")), str(v.get("message", p.decode("utf-8", "replace"))))
    if t == ord("X"):
        return Exit(p.decode("utf-8", "replace"))
    return Unknown(t, p)


class PaneStream:
    """One pane streamed with the stream-pane verb."""

    def __init__(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter, info: dict[str, Any]):
        self.info = info
        self.window: str = info.get("window", "")
        self.seq: int = int(info.get("seq", 0))
        self.cols: int = int(info.get("cols", 0))
        self.rows: int = int(info.get("rows", 0))
        self.exit: Exit | None = None
        self._r = reader
        self._w = writer
        self._text = bytearray()

    @classmethod
    async def start(cls, reader: asyncio.StreamReader, writer: asyncio.StreamWriter, params: dict[str, Any]) -> PaneStream:
        req = {"id": 1, "verb": "stream-pane", "params": params}
        writer.write(json.dumps(req).encode() + b"\n")
        line = await reader.readline()
        if not line:
            raise StreamRefused("the daemon stream ended before the stream-pane reply")
        reply = json.loads(line)
        err = reply.get("error")
        if err:
            msg = err.get("message", "stream-pane failed") if isinstance(err, dict) else str(err)
            writer.transport.abort()
            raise StreamRefused(msg, err)
        return cls(reader, writer, reply.get("result") or {})

    def __aiter__(self) -> PaneStream:
        return self

    async def __anext__(self) -> PaneFrame:
        f = await self.next()
        if f is None:
            raise StopAsyncIteration
        return f

    async def next(self, timeout: float | None = None) -> PaneFrame | None:
        """Read the next frame. Returns None at the end of the stream."""
        return await asyncio.wait_for(self._next(), timeout)

    async def _next(self) -> PaneFrame | None:
        if self.exit is not None:
            return None
        try:
            head = await self._r.readexactly(5)
        except asyncio.IncompleteReadError:
            return None
        t = head[0]
        (n,) = struct.unpack(">I", head[1:])
        if n > MAX_STREAM_FRAME:
            raise ValueError(f"a stream-pane frame of {n} bytes is too long")
        payload = await self._r.readexactly(n)
        f = _parse(t, payload)
        if isinstance(f, Snapshot):
            self.seq, self.cols, self.rows = f.seq, f.cols, f.rows
            self._text = bytearray(f.data)
        elif isinstance(f, Output):
            self.seq = f.seq
            self._text += f.data
        elif isinstance(f, Resize):
            self.seq, self.cols, self.rows = f.seq, f.cols, f.rows
        elif isinstance(f, Exit):
            self.exit = f
        return f

    @property
    def text(self) -> bytes:
        """The bytes read since the last Snapshot, the Snapshot included."""
        return bytes(self._text)

    async def expect(self, needle: bytes | str, timeout: float = 10.0) -> bytes:
        """Read until the bytes since the last Snapshot hold needle. Returns those bytes."""
        if isinstance(needle, str):
            needle = needle.encode()

        async def run() -> bytes:
            while needle not in self._text:
                if await self._next() is None:
                    raise EOFError(f"the pane stream ended before {needle!r} appeared")
            return bytes(self._text)

        return await asyncio.wait_for(run(), timeout)

    def _frame(self, t: str, payload: bytes) -> None:
        self._w.write(t.encode() + struct.pack(">I", len(payload)) + payload)

    def write(self, data: bytes | str) -> None:
        """Type data into the pane. Longer data goes in more than one frame."""
        if isinstance(data, str):
            data = data.encode()
        for i in range(0, len(data), MAX_INPUT):
            self._frame("I", data[i : i + MAX_INPUT])

    def lease(self, cols: int, rows: int) -> None:
        """Hold the pane at most cols by rows. Send it again every 10 seconds. 0, 0 ends the lease."""
        self._frame("L", struct.pack(">HH", cols, rows))

    def shown(self, state: int) -> None:
        """Say if the pane is on the screen: 0 hidden, 1 shown, 2 shown with the focus."""
        self._frame("F", bytes([state]))

    async def close(self) -> None:
        if not self._w.is_closing():
            self._w.write_eof()
        self._w.transport.abort()


class PaneOutput:
    """A pane-output stream of TRP (section 7.1). seq is the offset after the last byte read."""

    def __init__(self, header: PaneOutputHeader, attach: int, reader: asyncio.StreamReader, writer: asyncio.StreamWriter):
        self.pane = header.pane
        self.seq = header.seq
        self.gap = header.gap
        self.replay = header.replay
        self.attach = attach
        self._r = reader
        self._w = writer

    @classmethod
    async def open(cls, op: StreamOpen, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> PaneOutput:
        f = await frame.read(reader)
        if f is None or f.type != Type.PANE_OUTPUT_HEADER:
            raise ValueError("a pane-output stream does not start with PaneOutputHeader")
        return cls(PaneOutputHeader.decode(f.body), op.transfer, reader, writer)

    async def read(self) -> bytes | None:
        """Return the next output bytes, or None at the end of the stream."""
        while True:
            try:
                f = await frame.read(self._r)
            except ConnectionError:
                return None
            if f is None:
                return None
            if f.type != Type.PANE_OUTPUT:
                continue
            self.seq += len(f.body)
            return f.body

    def __aiter__(self) -> PaneOutput:
        return self

    async def __anext__(self) -> bytes:
        b = await self.read()
        if b is None:
            raise StopAsyncIteration
        return b

    def close(self) -> None:
        self._w.transport.abort()


class InputFull(Exception):
    """The log did not take an input: too much input waits for the server.

    The input has no seq and was not sent. Drop it, or try again after an ack.
    """


class InputLog:
    """The input of one pane: each Input is kept until the server acknowledges it (section 7.4).

    A full log refuses new input and keeps the old: the seqs of the held
    inputs have no hole, and a server ends a stream whose seq skips ahead.
    """

    MAX_HELD = 4096
    MAX_HELD_BYTES = 4 << 20

    def __init__(self) -> None:
        self.next_seq = 1
        self.acked = 0
        self.held: deque[Input] = deque()
        # The session the seqs count in. Seqs start at 1 in each session (section 7.4).
        self.session: bytes | None = None
        self._bytes = 0
        self._changed = asyncio.Event()

    def add(self, data: bytes) -> Input:
        """Number data and keep it. Raises InputFull, and takes nothing, when the log is full."""
        n = len(self.held)
        if n >= self.MAX_HELD or (n > 0 and self._bytes + len(data) > self.MAX_HELD_BYTES):
            raise InputFull("too much input waits for the server")
        inp = Input(seq=self.next_seq, data=bytes(data))
        self.next_seq += 1
        self.held.append(inp)
        self._bytes += len(inp.data)
        return inp

    def bind(self, session: bytes) -> None:
        """Tie the log to a session.

        When the session is another one (the server did not resume it), the
        held inputs are numbered again from 1.
        """
        old, self.session = self.session, bytes(session)
        if old is None or old == self.session:
            return
        for i, inp in enumerate(self.held):
            inp.seq = i + 1
        self.acked = 0
        self.next_seq = len(self.held) + 1

    def ack(self, seq: int) -> None:
        if seq <= self.acked:
            return
        self.acked = seq
        while self.held and self.held[0].seq <= seq:
            self._bytes -= len(self.held.popleft().data)
        self._changed.set()
        self._changed = asyncio.Event()


class InputStream:
    """An input stream of TRP: Input frames out, InputAck frames back."""

    def __init__(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter, log: InputLog):
        self.log = log
        self._r = reader
        self._w = writer
        held = b"".join(frame.encode(Type.INPUT, inp.encode()) for inp in log.held)
        if held:
            writer.write(held)
        self.done = asyncio.ensure_future(self._read_acks())

    async def _read_acks(self) -> None:
        try:
            while True:
                f = await frame.read(self._r)
                if f is None:
                    return
                if f.type == Type.INPUT_ACK:
                    self.log.ack(InputAck.decode(f.body).seq)
        except (ConnectionError, ValueError):
            return

    def send(self, data: bytes | str) -> int:
        """Send data to the pane. Returns the seq of the Input.

        Raises InputFull when the log is full. The stream stays good.
        """
        if isinstance(data, str):
            data = data.encode()
        if len(data) > MAX_INPUT:
            raise ValueError("an Input holds at most 64 KiB")
        if self.done.done():
            self.log.add(data)
            raise ConnectionError("the input stream ended; open a new one to send the held input")
        inp = self.log.add(data)
        self._w.write(frame.encode(Type.INPUT, inp.encode()))
        return inp.seq

    async def wait_acked(self, seq: int, timeout: float = 10.0) -> None:
        """Wait until the server acknowledged every Input up to seq."""

        async def run() -> None:
            while self.log.acked < seq:
                if self.done.done():
                    raise ConnectionError("the input stream ended before the ack")
                waiter = asyncio.ensure_future(self.log._changed.wait())
                await asyncio.wait({waiter, self.done}, return_when=asyncio.FIRST_COMPLETED)
                waiter.cancel()

        await asyncio.wait_for(run(), timeout)

    def close(self) -> None:
        if not self._w.is_closing():
            self._w.write_eof()
