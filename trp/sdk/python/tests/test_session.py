"""Session tests against a scripted QUIC server.

The server runs no session logic of its own: each test reads what the client
sent and writes what it wants. Run with: python -m unittest discover tests
"""

from __future__ import annotations

import asyncio
import hashlib
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from aioquic.asyncio import QuicConnectionProtocol, serve  # noqa: E402
from aioquic.quic import events  # noqa: E402
from aioquic.quic.configuration import QuicConfiguration  # noqa: E402
from cryptography import x509  # noqa: E402
from cryptography.hazmat.primitives import serialization  # noqa: E402

from tuios_trp import Client, InputLog, load_key  # noqa: E402
from tuios_trp import frame  # noqa: E402
from tuios_trp.frame import Family, Type  # noqa: E402
from tuios_trp.messages import Error, Event, Input, InputAck, StreamOpen, Verb, Welcome  # noqa: E402
from tuios_trp.transport import pin_text  # noqa: E402

SESSION_A = b"\x0a" * 16
SESSION_B = b"\x0b" * 16


class ServerConn(QuicConnectionProtocol):
    """One client connection, as the server sees it."""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.accepted: asyncio.Queue = asyncio.Queue()
        self.stopped: set[int] = set()
        self.reset: set[int] = set()
        self.changed = asyncio.Event()
        # A StreamWriter closes its stream when it is collected: keep them all.
        self.writers: list[asyncio.StreamWriter] = []

    def quic_event_received(self, event: events.QuicEvent) -> None:
        if isinstance(event, events.StopSendingReceived):
            self.stopped.add(event.stream_id)
        elif isinstance(event, events.StreamReset):
            self.reset.add(event.stream_id)
        super().quic_event_received(event)
        self.changed.set()
        self.changed = asyncio.Event()

    async def until(self, cond, timeout: float, what: str) -> None:
        async def run() -> None:
            while not cond():
                await self.changed.wait()

        try:
            await asyncio.wait_for(run(), timeout)
        except TimeoutError:
            raise AssertionError(f"timed out waiting for {what}") from None

    async def accept(self) -> tuple[asyncio.StreamReader, asyncio.StreamWriter, StreamOpen]:
        r, w = await asyncio.wait_for(self.accepted.get(), 5)
        self.writers.append(w)
        f = await frame.read(r)
        assert f is not None and f.type == Type.STREAM_OPEN
        return r, w, StreamOpen.decode(f.body)

    async def open(self, op: StreamOpen) -> tuple[int, asyncio.StreamReader, asyncio.StreamWriter]:
        r, w = await self.create_stream()
        self.writers.append(w)
        w.write(frame.encode(Type.STREAM_OPEN, op.encode()))
        return w.get_extra_info("stream_id"), r, w


async def read_type(r: asyncio.StreamReader, typ: int) -> frame.Frame:
    while True:
        f = await asyncio.wait_for(frame.read(r), 5)
        assert f is not None, f"the stream ended before frame type {typ}"
        if f.type == typ:
            return f


class FakeServer:
    def __init__(self) -> None:
        self.dir = tempfile.mkdtemp(prefix="trp-fake-")
        key = os.path.join(self.dir, "tls.key")
        cert = os.path.join(self.dir, "tls.crt")
        subprocess.run(
            ["openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes",
             "-keyout", key, "-out", cert, "-days", "1", "-subj", "/CN=trp-test"],
            check=True, capture_output=True,
        )
        subprocess.run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "test", "-f", os.path.join(self.dir, "id")], check=True)
        self.signer = load_key(os.path.join(self.dir, "id"))
        c = x509.load_pem_x509_certificate(Path(cert).read_bytes())
        spki = c.public_key().public_bytes(serialization.Encoding.DER, serialization.PublicFormat.SubjectPublicKeyInfo)
        self.pin = pin_text(hashlib.sha256(spki).digest())
        self.cfg = QuicConfiguration(is_client=False, alpn_protocols=["tuios/1"], max_datagram_frame_size=65536)
        self.cfg.load_cert_chain(cert, key)
        self.conns: asyncio.Queue[ServerConn] = asyncio.Queue()
        self.port = 0
        self.server = None

    async def start(self) -> None:
        def make(*args, **kwargs) -> ServerConn:
            sc = ServerConn(*args, **kwargs)
            sc._stream_handler = lambda r, w: sc.accepted.put_nowait((r, w))
            self.conns.put_nowait(sc)
            return sc

        self.server = await serve("127.0.0.1", 0, configuration=self.cfg, create_protocol=make)
        self.port = self.server._transport.get_extra_info("sockname")[1]

    async def connect(self, welcome: Welcome, resume_token: bytes = b"") -> tuple[Client, ServerConn, asyncio.StreamReader, asyncio.StreamWriter]:
        task = asyncio.ensure_future(
            Client.connect(f"tuios://127.0.0.1:{self.port}", pin=self.pin, signers=[self.signer], resume_token=resume_token, timeout=5, heartbeat=60)
        )
        sc = await asyncio.wait_for(self.conns.get(), 5)
        r, w, op = await sc.accept()
        assert op.family == Family.CONTROL
        await read_type(r, Type.HELLO)
        await read_type(r, Type.AUTH)
        w.write(frame.encode(Type.WELCOME, welcome.encode()))
        return await task, sc, r, w

    def close(self) -> None:
        if self.server:
            self.server.close()
        shutil.rmtree(self.dir, ignore_errors=True)


async def inputs(r: asyncio.StreamReader, n: int) -> list[Input]:
    return [Input.decode((await read_type(r, Type.INPUT)).body) for _ in range(n)]


class SessionTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self) -> None:
        self.servers: list[FakeServer] = []
        self.clients: list[Client] = []

    async def asyncTearDown(self) -> None:
        for c in self.clients:
            await c.close()
        for s in self.servers:
            s.close()

    async def server(self) -> FakeServer:
        s = FakeServer()
        await s.start()
        self.servers.append(s)
        return s

    async def connect(self, srv: FakeServer, welcome: Welcome, resume_token: bytes = b""):
        c, sc, r, w = await srv.connect(welcome, resume_token)
        self.clients.append(c)
        return c, sc, r, w

    async def cut_after_two_keys(self, srv: FakeServer, log: InputLog) -> bytes:
        c, sc, _, _ = await self.connect(srv, Welcome(session_id=SESSION_A, resume_token=b"tok"))
        inp = await c.open_input("p1", log=log)
        r, w, op = await sc.accept()
        self.assertEqual(op.family, Family.INPUT)
        inp.send("a")
        inp.send("b")
        self.assertEqual([i.seq for i in await inputs(r, 2)], [1, 2])
        w.write(frame.encode(Type.INPUT_ACK, InputAck(seq=1).encode()))
        await inp.wait_acked(1)
        token = c.resume_token
        sc.close()
        await c.close()
        return token

    async def test_held_input_renumbered_on_new_session(self) -> None:
        log = InputLog()
        token = await self.cut_after_two_keys(await self.server(), log)
        # The server restarted: it no longer holds the session.
        c, sc, _, _ = await self.connect(await self.server(), Welcome(session_id=SESSION_B, resume_token=b"tok2", resumed=False), token)
        self.assertFalse(c.resumed)
        inp = await c.open_input("p1", log=log)
        r, _, _ = await sc.accept()
        (held,) = await inputs(r, 1)
        self.assertEqual(held.seq, 1, "the held input keeps its old seq")
        self.assertEqual(held.data, b"b")
        self.assertEqual(inp.send("c"), 2)

    async def test_held_input_keeps_seq_on_resume(self) -> None:
        srv = await self.server()
        log = InputLog()
        token = await self.cut_after_two_keys(srv, log)
        c, sc, _, _ = await self.connect(srv, Welcome(session_id=SESSION_A, resume_token=b"tok", resumed=True), token)
        inp = await c.open_input("p1", log=log)
        r, _, _ = await sc.accept()
        (held,) = await inputs(r, 1)
        self.assertEqual(held.seq, 2)
        self.assertEqual(inp.send("c"), 3)

    async def test_unknown_family_closes_both_sides(self) -> None:
        srv = await self.server()
        c, sc, _, _ = await self.connect(srv, Welcome(session_id=SESSION_A))
        sid, r, w = await sc.open(StreamOpen(family=Family.TRANSFER))
        w.write(bytes(4096))
        e = Error.decode((await read_type(r, Type.ERROR)).body)
        await sc.until(lambda: sid in sc.stopped, 3, "the client to stop the stream")
        # Spec 4.1: the receiver of an unknown family sends Error with code PROTOCOL.
        self.assertEqual(e.code, 1)
        self.assertEqual(await asyncio.wait_for(frame.read(r), 5), None)

    async def subscribe_timed_out(self, early: bool) -> None:
        srv = await self.server()
        c, sc, ctl, _ = await self.connect(srv, Welcome(session_id=SESSION_A))
        sub = asyncio.ensure_future(c.subscribe({}, timeout=0.5 if early else 0.3))
        vid = Verb.decode((await read_type(ctl, Type.VERB)).body).id
        if not early:
            with self.assertRaises(TimeoutError):
                await sub
        sid, _, w = await sc.open(StreamOpen(family=Family.EVENTS, transfer=vid))
        w.write(frame.encode(Type.EVENT, Event(type="test").encode()))
        if early:
            with self.assertRaises(TimeoutError):
                await sub
        await sc.until(lambda: sid in sc.reset or sid in sc.stopped, 3, "the client to end the events stream")
        self.assertEqual(c._events, {})

    async def test_events_after_subscribe_timeout_ended(self) -> None:
        await self.subscribe_timed_out(early=False)

    async def test_events_before_subscribe_timeout_ended(self) -> None:
        await self.subscribe_timed_out(early=True)


if __name__ == "__main__":
    unittest.main()
