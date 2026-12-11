"""The QUIC carrier of TRP (section 2 of the spec), on aioquic.

The client checks the server key against a pin, the SHA-256 of its DER
SubjectPublicKeyInfo, and refuses a server that does not agree to ALPN
tuios/1. aioquic has no TLS exporter, so this module keeps the exporter
master secret of each handshake (RFC 8446 section 7.5) for the key proof.

Version 1 of this SDK does not build the TCP fallback of section 2.3.
"""

from __future__ import annotations

import asyncio
import base64
import contextlib
import hashlib
import hmac
import ssl
from collections.abc import Callable

from aioquic import tls
from aioquic.asyncio import QuicConnectionProtocol
from aioquic.asyncio.client import connect as quic_connect
from aioquic.quic import events
from aioquic.quic.configuration import QuicConfiguration
from cryptography.hazmat.primitives import hashes, serialization

ALPN = "tuios/1"
DEFAULT_PORT = 7878


class PinMismatch(ConnectionError):
    """The key of the server does not match the pin."""


class ConnectionClosed(ConnectionError):
    """The connection closed. code and reason are the close code and reason of the peer, when it gave one."""

    def __init__(self, message: str, code: int | None = None, reason: str = ""):
        super().__init__(message)
        self.code = code
        self.reason = reason


def parse_pin(text: str) -> bytes:
    """Read a pin in its text form, SHA256: and 43 base64 characters."""
    rest = text.removeprefix("SHA256:")
    if rest == text or len(rest) != 43:
        raise ValueError("a pin is SHA256: and 43 base64 characters")
    try:
        raw = base64.b64decode(rest + "=", validate=True)
    except ValueError:
        raise ValueError("a pin is SHA256: and 43 base64 characters") from None
    if len(raw) != 32:
        raise ValueError("a pin is SHA256: and 43 base64 characters")
    return raw


def pin_text(raw: bytes) -> str:
    return "SHA256:" + base64.b64encode(raw).decode("ascii").rstrip("=")


def pin_of_spki(spki_der: bytes) -> bytes:
    return hashlib.sha256(spki_der).digest()


# The DER SubjectPublicKeyInfo of an Ed25519 key is this prefix and the key.
ED25519_SPKI_PREFIX = bytes.fromhex("302a300506032b6570032100")


def pin_of_node(node: bytes) -> bytes:
    """The pin of a node id: the 32-byte Ed25519 key of a server."""
    return pin_of_spki(ED25519_SPKI_PREFIX + node)


_patched = False


def _keep_exporter_secret() -> None:
    """Make every aioquic key schedule keep its exporter master secret.

    The application traffic secrets and the exporter master secret come from
    the same master secret and the same transcript (ClientHello up to the
    server Finished), so the secret is taken when "c ap traffic" is derived.
    """
    global _patched
    if _patched:
        return
    orig = tls.KeySchedule.derive_secret

    def derive_secret(self, label: bytes) -> bytes:
        out = orig(self, label)
        if label == b"c ap traffic":
            self.tuios_exporter_master = orig(self, b"exp master")
        return out

    tls.KeySchedule.derive_secret = derive_secret
    _patched = True


_keep_exporter_secret()


def export_keying_material(ctx: tls.Context, label: str, context: bytes, length: int) -> bytes:
    """TLS-Exporter(label, context, length) of RFC 8446 section 7.5."""
    ks = getattr(ctx, "key_schedule", None)
    master = getattr(ks, "tuios_exporter_master", None)
    if ks is None or master is None:
        raise ConnectionError("the TLS handshake is not complete")
    algo = ks.algorithm
    empty = hashes.Hash(algo)
    secret = tls.hkdf_expand_label(algo, master, label.encode(), empty.finalize(), algo.digest_size)
    h = hashes.Hash(algo)
    h.update(context)
    return tls.hkdf_expand_label(algo, secret, b"exporter", h.finalize(), length)


StreamHandler = Callable[[asyncio.StreamReader, asyncio.StreamWriter], None]


class Connection(QuicConnectionProtocol):
    """A QUIC connection to a TRP server."""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.close_code: int | None = None
        self.close_reason = ""
        self.datagram_handler: Callable[[bytes], None] | None = None

    def quic_event_received(self, event: events.QuicEvent) -> None:
        if isinstance(event, events.ConnectionTerminated):
            self.close_code = event.error_code
            self.close_reason = event.reason_phrase
        elif isinstance(event, events.DatagramFrameReceived) and self.datagram_handler:
            self.datagram_handler(event.data)
        super().quic_event_received(event)

    @property
    def closed(self) -> bool:
        return self._closed.is_set()

    def export_keying_material(self, label: str, context: bytes, length: int) -> bytes:
        return export_keying_material(self._quic.tls, label, context, length)

    def peer_pin(self) -> bytes:
        cert = self._quic.tls._peer_certificate
        if cert is None:
            raise PinMismatch("the server sent no certificate")
        spki = cert.public_key().public_bytes(serialization.Encoding.DER, serialization.PublicFormat.SubjectPublicKeyInfo)
        return pin_of_spki(spki)

    def check_peer(self, pin: bytes) -> None:
        if self._quic.tls.alpn_negotiated != ALPN:
            raise PinMismatch("the server did not agree to protocol tuios/1")
        if not hmac.compare_digest(self.peer_pin(), pin):
            raise PinMismatch("the server key does not match the pin")

    def close_with(self, code: int, reason: str = "") -> None:
        self._quic.close(error_code=code, reason_phrase=reason)
        self.transmit()


async def dial(
    host: str,
    port: int,
    pin: bytes,
    *,
    stream_handler: StreamHandler | None = None,
    server_name: str = "tuios",
    timeout: float = 10.0,
    stack: contextlib.AsyncExitStack,
) -> Connection:
    """Open a QUIC connection to host:port and check the server key against pin.

    The connection closes when stack closes.
    """
    cfg = QuicConfiguration(
        is_client=True,
        alpn_protocols=[ALPN],
        verify_mode=ssl.CERT_NONE,
        server_name=server_name,
        max_datagram_frame_size=65536,
        idle_timeout=60.0,
    )
    cm = quic_connect(host, port, configuration=cfg, create_protocol=Connection, stream_handler=stream_handler)
    try:
        conn: Connection = await asyncio.wait_for(stack.enter_async_context(cm), timeout)
    except TimeoutError:
        raise ConnectionError(f"no TRP server answered on {host}:{port} over QUIC") from None
    try:
        conn.check_peer(pin)
    except PinMismatch as e:
        conn.close_with(1, str(e))
        raise
    return conn
