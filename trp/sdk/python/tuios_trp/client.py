"""The TRP client: session setup, verbs, events and streams.

    async with await Client.connect("tuios://host/work", pin="SHA256:...") as c:
        sessions = await c.call("list-sessions")

See docs/protocol/TRP.md for the protocol.
"""

from __future__ import annotations

import asyncio
import contextlib
import itertools
import hmac
import json
import time
from collections.abc import AsyncIterator, Sequence
from typing import Any
from urllib.parse import urlsplit

from . import frame
from .frame import Family, Type
from .messages import (
    Auth,
    AuthResult,
    Error,
    Event,
    Hello,
    PaneSeq,
    Ping,
    Pong,
    StreamOpen,
    Verb,
    VerbResult,
    Welcome,
)
from .panes import InputLog, InputStream, PaneOutput, PaneStream
from .sshsig import Signer, default_signers, fingerprint, sign_proof
from .transport import DEFAULT_PORT, Connection, ConnectionClosed, PinMismatch, dial, parse_pin, pin_of_node

VERSION = "0.1.0"
BUILD = "tuios-trp-python/" + VERSION

PROTOCOL_VERSION = 1
EXPORTER_LABEL = "EXPORTER-tuios-auth"
EXPORTER_LEN = 32
MAX_AUTH_TRIES = 8
HEARTBEAT_INTERVAL = 15.0
HEARTBEAT_MISSES = 2
CAP_STATE_SYNC = 1

CODE_OK = 0
CODE_PROTOCOL = 1
CODE_NOT_AUTHORIZED = 2
CODE_TIMEOUT = 3
CODE_NOT_ALLOWED = 4


class ProtocolError(ConnectionError):
    """The server broke the session protocol."""


class NotAuthorized(PermissionError):
    """The server accepted none of the keys."""


class VerbError(Exception):
    """A verb failed. message is the error text, result the error object of the daemon when it sent one."""

    def __init__(self, verb: str, message: str, result: Any = None):
        super().__init__(f"{verb}: {message}")
        self.verb = verb
        self.message = message
        self.result = result

    @property
    def code(self) -> str | None:
        if isinstance(self.result, dict):
            return self.result.get("code")
        return None


def check_node(node: bytes, pin: bytes) -> bytes:
    """Check Welcome.node against the pin that the transport checked.

    Returns the node id, or b"" when the server sent none. Raises
    ProtocolError for a node id that is not 32 bytes and PinMismatch for one
    that gives another pin (section 5.2 of the spec).
    """
    if not node:
        return b""
    if len(node) != 32:
        raise ProtocolError("the server sent a node id that is not 32 bytes")
    if not hmac.compare_digest(pin_of_node(node), pin):
        raise PinMismatch("the node id in Welcome does not match the server key")
    return node


def parse_target(target: str) -> tuple[str, int, str]:
    """Read tuios://host[:port]/session, host:port or host. Returns host, port and session."""
    if "://" not in target:
        target = "tuios://" + target
    u = urlsplit(target)
    if u.scheme != "tuios":
        raise ValueError(f"{target!r} is not a tuios:// URI")
    if not u.hostname:
        raise ValueError(f"{target!r} names no host")
    return u.hostname, u.port or DEFAULT_PORT, u.path.strip("/")


class EventStream:
    """The events of one subscribe call, in order."""

    def __init__(self, client: Client, verb_id: int, result: Any, queue: asyncio.Queue[Event | None] | None = None):
        self.result = result
        self._client = client
        self._id = verb_id
        self._queue: asyncio.Queue[Event | None] = queue if queue is not None else client._events_queue(verb_id)

    def __aiter__(self) -> AsyncIterator[Event]:
        return self

    async def __anext__(self) -> Event:
        ev = await self._queue.get()
        if ev is None:
            raise StopAsyncIteration
        return ev

    async def next(self, timeout: float | None = None) -> Event:
        """Wait for the next event. Raises StopAsyncIteration when the stream ended."""
        return await asyncio.wait_for(self.__anext__(), timeout)


class Client:
    """A TRP session with a tuios server."""

    def __init__(self) -> None:
        self.conn: Connection
        self.host = ""
        self.port = 0
        self.session = ""
        self.session_id = b""
        self.resume_token = b""
        self.resumed = False
        self.caps = 0
        self.principal = ""
        # node is the server's node id from Welcome, checked against the pin.
        # Empty when the server sent none.
        self.node = b""
        self.key_fingerprint = ""
        self._pin = b""
        self.rtt: float | None = None
        self._stack = contextlib.AsyncExitStack()
        self._ids = itertools.count(1)
        self._pending: dict[int, tuple[str, asyncio.Future[VerbResult]]] = {}
        self._events: dict[int, asyncio.Queue[Event | None]] = {}
        self._event_writers: dict[int, asyncio.StreamWriter] = {}
        self._pane_outputs: asyncio.Queue[PaneOutput] = asyncio.Queue()
        self._tasks: set[asyncio.Task] = set()
        self._ctl_r: asyncio.StreamReader
        self._ctl_w: asyncio.StreamWriter
        self._last_recv = time.monotonic()
        self._ping_seq = 0
        self._pings: dict[int, asyncio.Future[float]] = {}
        self._closed: asyncio.Future[None]
        self._close_error: BaseException | None = None

    @classmethod
    async def connect(
        cls,
        target: str,
        *,
        pin: str | bytes,
        signers: Sequence[Signer] | None = None,
        build: str = BUILD,
        caps: int = 0,
        resume_token: bytes = b"",
        panes: Sequence[tuple[str, int]] = (),
        timeout: float = 60.0,
        heartbeat: float = HEARTBEAT_INTERVAL,
    ) -> Client:
        """Connect to target, check the server key against pin and prove an SSH key.

        signers default to the keys of ssh-agent and the default key files.
        """
        c = cls()
        c.host, c.port, c.session = parse_target(target)
        raw_pin = parse_pin(pin) if isinstance(pin, str) else pin
        if signers is None:
            signers = await default_signers()
        if not signers:
            raise NotAuthorized("no SSH key to prove: start ssh-agent or give a key")
        c._closed = asyncio.get_running_loop().create_future()
        c._pin = raw_pin
        try:
            c.conn = await dial(c.host, c.port, raw_pin, stream_handler=c._on_stream, stack=c._stack)
            await asyncio.wait_for(c._handshake(signers, build, caps, resume_token, panes), timeout)
        except BaseException:
            await c._stack.aclose()
            raise
        c._spawn(c._read_control())
        c._spawn(c._beat(heartbeat))
        return c

    async def __aenter__(self) -> Client:
        return self

    async def __aexit__(self, *exc: object) -> None:
        await self.close()

    # Session setup.

    async def _handshake(self, signers, build, caps, resume_token, panes) -> None:
        self._ctl_r, self._ctl_w = await self.conn.create_stream()
        hello = Hello(
            version=PROTOCOL_VERSION,
            caps=caps,
            resume_token=resume_token,
            panes=[PaneSeq(pane=p, seq=s) for p, s in panes],
            build=build,
        )
        self._ctl_w.write(
            frame.encode(Type.STREAM_OPEN, StreamOpen(family=Family.CONTROL).encode())
            + frame.encode(Type.HELLO, hello.encode())
        )
        msg = self.conn.export_keying_material(EXPORTER_LABEL, b"", EXPORTER_LEN)
        tries = 0
        refusals: list[str] = []
        for signer in signers:
            if tries >= MAX_AUTH_TRIES:
                break
            tries += 1
            proof = await sign_proof(signer, msg)
            self._ctl_w.write(frame.encode(Type.AUTH, Auth(sig=proof).encode()))
            while True:
                f = await self._next_control_frame()
                if f.type == Type.VERB_RESULT:
                    continue
                if f.type == Type.AUTH_RESULT:
                    refusals.append(AuthResult.decode(f.body).message)
                    break
                if f.type == Type.WELCOME:
                    wel = Welcome.decode(f.body)
                    if len(wel.session_id) != 16:
                        raise ProtocolError("the server sent a session id that is not 16 bytes")
                    try:
                        self.node = check_node(wel.node, self._pin)
                    except (ProtocolError, PinMismatch) as e:
                        self.conn.close_with(CODE_PROTOCOL, str(e))
                        raise
                    self.session_id = wel.session_id
                    self.resume_token = wel.resume_token
                    self.resumed = wel.resumed
                    self.caps = wel.caps
                    self.principal = wel.principal
                    self.key_fingerprint = fingerprint(signer.public_blob)
                    return
                raise ProtocolError(f"the server sent frame type {f.type} during the handshake")
        why = refusals[-1] if refusals else "no key was tried"
        raise NotAuthorized(f"the server accepted none of the keys: {why}")

    async def _next_control_frame(self) -> frame.Frame:
        try:
            f = await frame.read(self._ctl_r)
        except (ConnectionError, asyncio.IncompleteReadError):
            f = None
        if f is None:
            raise self._closed_error()
        self._last_recv = time.monotonic()
        return f

    def _closed_error(self) -> ConnectionClosed:
        code = self.conn.close_code
        reason = self.conn.close_reason
        if code is None:
            return ConnectionClosed("the connection to the server ended")
        msg = f"the server closed the connection (code {code})"
        if reason:
            msg += f": {reason}"
        return ConnectionClosed(msg, code, reason)

    # Control stream.

    def _spawn(self, coro) -> asyncio.Task:
        t = asyncio.ensure_future(coro)
        self._tasks.add(t)
        t.add_done_callback(self._tasks.discard)
        return t

    async def _read_control(self) -> None:
        try:
            while True:
                f = await self._next_control_frame()
                if f.type == Type.PING:
                    self._send(Type.PONG, Pong.decode(f.body).encode())
                elif f.type == Type.PONG:
                    p = Pong.decode(f.body)
                    rtt = (time.time_ns() - p.time) / 1e9
                    if p.seq == self._ping_seq:
                        self.rtt = rtt
                    fut = self._pings.pop(p.seq, None)
                    if fut is not None and not fut.done():
                        fut.set_result(rtt)
                elif f.type == Type.VERB_RESULT:
                    res = VerbResult.decode(f.body)
                    entry = self._pending.pop(res.id, None)
                    if entry and not entry[1].done():
                        entry[1].set_result(res)
                elif f.type == Type.ERROR:
                    e = Error.decode(f.body)
                    raise ConnectionClosed(f"the server ended the session: {e.message}", e.code, e.message)
        except BaseException as e:
            self._fail(e)

    async def _beat(self, interval: float) -> None:
        try:
            while not self._closed.done():
                await asyncio.sleep(interval)
                if time.monotonic() - self._last_recv > HEARTBEAT_MISSES * interval:
                    self._fail(ConnectionClosed("the server stopped answering"))
                    self.conn.close_with(CODE_TIMEOUT, "the server stopped answering")
                    return
                self._ping_seq += 1
                self._send(Type.PING, Ping(seq=self._ping_seq, time=time.time_ns()).encode())
        except ConnectionError as e:
            self._fail(e)

    async def ping(self, timeout: float = 10.0) -> float:
        """Ping the server on the control stream. Returns the round trip in seconds."""
        self._ping_seq += 1
        seq = self._ping_seq
        fut: asyncio.Future[float] = asyncio.get_running_loop().create_future()
        self._pings[seq] = fut
        try:
            self._send(Type.PING, Ping(seq=seq, time=time.time_ns()).encode())
            return await asyncio.wait_for(fut, timeout)
        finally:
            self._pings.pop(seq, None)

    def _fail(self, err: BaseException) -> None:
        if self._closed.done():
            return
        if isinstance(err, asyncio.CancelledError):
            err = ConnectionClosed("the client closed the connection")
        elif not isinstance(err, ConnectionError):
            err = ProtocolError(str(err))
        self._close_error = err
        self._closed.set_result(None)
        for _, fut in self._pending.values():
            if not fut.done():
                fut.set_exception(err)
        self._pending.clear()
        for pfut in self._pings.values():
            if not pfut.done():
                pfut.set_exception(err)
        self._pings.clear()
        for q in self._events.values():
            q.put_nowait(None)

    def _send(self, typ: int, body: bytes) -> None:
        if self._closed.done():
            raise self._close_error or ConnectionClosed("the connection is closed")
        self._ctl_w.write(frame.encode(typ, body))

    @property
    def closed(self) -> bool:
        return self._closed.done()

    async def wait_closed(self) -> BaseException | None:
        """Wait until the session ends. Returns why."""
        await asyncio.shield(self._closed)
        return self._close_error

    async def close(self) -> None:
        """End the session and close the connection."""
        if not self._closed.done():
            with contextlib.suppress(Exception):
                self.conn.close_with(CODE_OK, "")
            self._fail(ConnectionClosed("the client closed the connection"))
        for t in list(self._tasks):
            t.cancel()
        await self._stack.aclose()

    # Verbs and events.

    async def verb(self, name: str, params: dict[str, Any] | None = None, *, timeout: float | None = 60.0) -> VerbResult:
        """Send one verb and return its raw VerbResult."""
        vid = next(self._ids)
        fut: asyncio.Future[VerbResult] = asyncio.get_running_loop().create_future()
        self._pending[vid] = (name, fut)
        body = json.dumps(params).encode() if params else b""
        try:
            self._send(Type.VERB, Verb(id=vid, name=name, params=body).encode())
            return await asyncio.wait_for(fut, timeout)
        finally:
            self._pending.pop(vid, None)

    async def call(self, name: str, params: dict[str, Any] | None = None, *, timeout: float | None = 60.0) -> Any:
        """Send one verb and return its result as JSON. Raises VerbError when the verb fails."""
        res = await self.verb(name, params, timeout=timeout)
        return _verb_value(name, res)

    async def subscribe(self, params: dict[str, Any] | None = None, *, timeout: float | None = 60.0) -> EventStream:
        """Subscribe to events, with the params of the subscribe verb."""
        vid = next(self._ids)
        q: asyncio.Queue[Event | None] = asyncio.Queue()
        self._events[vid] = q
        fut: asyncio.Future[VerbResult] = asyncio.get_running_loop().create_future()
        self._pending[vid] = ("subscribe", fut)
        body = json.dumps(params).encode() if params else b""
        try:
            self._send(Type.VERB, Verb(id=vid, name="subscribe", params=body).encode())
            res = await asyncio.wait_for(fut, timeout)
        except BaseException:
            self._drop_events(vid)
            raise
        finally:
            self._pending.pop(vid, None)
        try:
            value = _verb_value("subscribe", res)
        except VerbError:
            self._drop_events(vid)
            raise
        return EventStream(self, vid, value, q)

    def _events_queue(self, vid: int) -> asyncio.Queue[Event | None]:
        q = self._events.get(vid)
        if q is None:
            q = asyncio.Queue()
            q.put_nowait(None)
        return q

    def _drop_events(self, vid: int) -> None:
        # A failed subscribe ends its events stream. A stream that comes
        # later finds no queue and _accept_stream aborts it.
        self._events.pop(vid, None)
        w = self._event_writers.pop(vid, None)
        if w is not None:
            w.transport.abort()

    # Streams.

    def _on_stream(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        self._spawn(self._accept_stream(reader, writer))

    async def _accept_stream(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        try:
            f = await asyncio.wait_for(frame.read(reader), 10)
            if f is None or f.type != Type.STREAM_OPEN or len(f.body) > 256:
                writer.transport.abort()
                return
            op = StreamOpen.decode(f.body)
        except (TimeoutError, ValueError, ConnectionError):
            writer.transport.abort()
            return
        if op.family == Family.EVENTS:
            vid = op.transfer
            q = self._events.get(vid)
            if q is None or vid in self._event_writers:
                writer.transport.abort()
                return
            self._event_writers[vid] = writer
            try:
                while True:
                    f = await frame.read(reader)
                    if f is None:
                        break
                    if f.type == Type.EVENT:
                        q.put_nowait(Event.decode(f.body))
            except (ValueError, ConnectionError):
                pass
            q.put_nowait(None)
            if self._event_writers.get(vid) is writer:
                del self._event_writers[vid]
                self._events.pop(vid, None)
        elif op.family == Family.PANE_OUTPUT:
            try:
                po = await PaneOutput.open(op, reader, writer)
            except (ValueError, ConnectionError):
                writer.transport.abort()
                return
            self._pane_outputs.put_nowait(po)
        else:
            # Spec 4.1: Error with code PROTOCOL, then close both sides.
            writer.write(frame.encode(Type.ERROR, Error(code=CODE_PROTOCOL, message="the client does not take this stream").encode()))
            writer.write_eof()
            self.conn._quic.stop_stream(writer.get_extra_info("stream_id"), 0)
            self.conn.transmit()

    async def open_stream(self, open: StreamOpen) -> tuple[asyncio.StreamReader, asyncio.StreamWriter]:
        """Open a stream and send its StreamOpen frame."""
        if self._closed.done():
            raise self._close_error or ConnectionClosed("the connection is closed")
        r, w = await self.conn.create_stream()
        w.write(frame.encode(Type.STREAM_OPEN, open.encode()))
        return r, w

    async def open_daemon(self) -> tuple[asyncio.StreamReader, asyncio.StreamWriter]:
        """Open a daemon stream: one connection to the local socket of the daemon, both ways."""
        return await self.open_stream(StreamOpen(family=Family.DAEMON))

    async def stream_pane(self, window: str, *, session: str | None = None, **params: Any) -> PaneStream:
        """Stream one pane with the stream-pane verb, on a daemon stream.

        The PaneStream gives the output of the pane and takes input for it.
        """
        p: dict[str, Any] = {"window": window}
        if session or self.session:
            p["session"] = session or self.session
        p.update(params)
        r, w = await self.open_daemon()
        return await PaneStream.start(r, w, p)

    async def next_pane_output(self, timeout: float | None = None) -> PaneOutput:
        """Wait for the next pane-output stream the server opens (section 7.1)."""
        return await asyncio.wait_for(self._pane_outputs.get(), timeout)

    async def open_input(self, pane: str, *, attach: int = 0, log: InputLog | None = None) -> InputStream:
        """Open an input stream for pane (section 7.4). Inputs that log holds unacknowledged go first."""
        r, w = await self.open_stream(StreamOpen(family=Family.INPUT, pane=pane, transfer=attach))
        log = log or InputLog()
        log.bind(self.session_id)
        return InputStream(r, w, log)


def _verb_value(name: str, res: VerbResult) -> Any:
    result = json.loads(res.result) if res.result else None
    if res.error:
        raise VerbError(name, res.error, result)
    return result
