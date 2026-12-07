"""SSH key proofs for TRP authentication (section 5.3 of the spec).

A proof is an sshsig blob (PROTOCOL.sshsig in OpenSSH) with the namespace
"tuios-trp-auth" over the TLS exporter value of the connection. Keys come from
OpenSSH private key files or from a running ssh-agent.
"""

from __future__ import annotations

import asyncio
import base64
import hashlib
import os
import struct
from pathlib import Path
from typing import Protocol

from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec, ed25519, padding, rsa
from cryptography.hazmat.primitives.asymmetric.utils import decode_dss_signature

NAMESPACE = "tuios-trp-auth"
MAGIC = b"SSHSIG"


def ssh_string(b: bytes) -> bytes:
    return struct.pack(">I", len(b)) + b


def _mpint(n: int) -> bytes:
    if n == 0:
        return ssh_string(b"")
    raw = n.to_bytes((n.bit_length() + 7) // 8, "big")
    if raw[0] & 0x80:
        raw = b"\x00" + raw
    return ssh_string(raw)


def _read_string(b: bytes, i: int) -> tuple[bytes, int]:
    if len(b) - i < 4:
        raise ValueError("truncated SSH string")
    (n,) = struct.unpack(">I", b[i : i + 4])
    if n > len(b) - i - 4:
        raise ValueError("truncated SSH string")
    return b[i + 4 : i + 4 + n], i + 4 + n


class Signer(Protocol):
    """A key that can make an SSH signature."""

    public_blob: bytes
    comment: str

    async def sign(self, data: bytes) -> bytes:
        """Return the SSH signature blob of data: a format string and the signature."""
        ...


def key_type(public_blob: bytes) -> str:
    return _read_string(public_blob, 0)[0].decode("ascii", "replace")


def fingerprint(public_blob: bytes) -> str:
    """The SHA256 fingerprint of a public key, as ssh-keygen -l prints it."""
    digest = hashlib.sha256(public_blob).digest()
    return "SHA256:" + base64.b64encode(digest).decode("ascii").rstrip("=")


class KeySigner:
    """A signer for a private key held in this process."""

    def __init__(self, key, comment: str = ""):
        if not isinstance(key, (ed25519.Ed25519PrivateKey, ec.EllipticCurvePrivateKey, rsa.RSAPrivateKey)):
            raise ValueError("the key is not an ed25519, ECDSA or RSA key")
        self._key = key
        self.comment = comment
        line = key.public_key().public_bytes(serialization.Encoding.OpenSSH, serialization.PublicFormat.OpenSSH)
        self.public_blob = base64.b64decode(line.split()[1])

    async def sign(self, data: bytes) -> bytes:
        k = self._key
        if isinstance(k, ed25519.Ed25519PrivateKey):
            return ssh_string(b"ssh-ed25519") + ssh_string(k.sign(data))
        if isinstance(k, rsa.RSAPrivateKey):
            sig = k.sign(data, padding.PKCS1v15(), hashes.SHA512())
            return ssh_string(b"rsa-sha2-512") + ssh_string(sig)
        size = k.curve.key_size
        algo = {256: hashes.SHA256(), 384: hashes.SHA384(), 521: hashes.SHA512()}[size]
        r, s = decode_dss_signature(k.sign(data, ec.ECDSA(algo)))
        name = {256: b"ecdsa-sha2-nistp256", 384: b"ecdsa-sha2-nistp384", 521: b"ecdsa-sha2-nistp521"}[size]
        return ssh_string(name) + ssh_string(_mpint(r) + _mpint(s))


def load_key(path: str | os.PathLike, password: bytes | None = None) -> KeySigner:
    """Load an OpenSSH private key file."""
    data = Path(path).read_bytes()
    key = serialization.load_ssh_private_key(data, password=password)
    return KeySigner(key, comment=str(path))


_AGENT_REQUEST_IDENTITIES = 11
_AGENT_IDENTITIES_ANSWER = 12
_AGENT_SIGN_REQUEST = 13
_AGENT_SIGN_RESPONSE = 14
_AGENT_RSA_SHA2_512 = 4


async def _agent_call(sock: str, msg: bytes) -> bytes:
    reader, writer = await asyncio.open_unix_connection(sock)
    try:
        writer.write(ssh_string(msg))
        await writer.drain()
        (n,) = struct.unpack(">I", await reader.readexactly(4))
        if n > 256 * 1024:
            raise ValueError("the ssh-agent answer is too long")
        return await reader.readexactly(n)
    finally:
        writer.close()


class AgentSigner:
    """A signer for a key held by ssh-agent."""

    def __init__(self, sock: str, public_blob: bytes, comment: str):
        self._sock = sock
        self.public_blob = public_blob
        self.comment = comment

    async def sign(self, data: bytes) -> bytes:
        flags = _AGENT_RSA_SHA2_512 if key_type(self.public_blob) == "ssh-rsa" else 0
        req = bytes([_AGENT_SIGN_REQUEST]) + ssh_string(self.public_blob) + ssh_string(data) + struct.pack(">I", flags)
        ans = await _agent_call(self._sock, req)
        if not ans or ans[0] != _AGENT_SIGN_RESPONSE:
            raise PermissionError("ssh-agent refused to sign")
        return _read_string(ans, 1)[0]


async def agent_signers(sock: str | None = None) -> list[AgentSigner]:
    """List the keys of the ssh-agent at sock, or at SSH_AUTH_SOCK. Returns [] when none runs."""
    sock = sock or os.environ.get("SSH_AUTH_SOCK")
    if not sock:
        return []
    try:
        ans = await _agent_call(sock, bytes([_AGENT_REQUEST_IDENTITIES]))
    except OSError:
        return []
    if not ans or ans[0] != _AGENT_IDENTITIES_ANSWER:
        return []
    (count,) = struct.unpack(">I", ans[1:5])
    i = 5
    out = []
    for _ in range(min(count, 64)):
        blob, i = _read_string(ans, i)
        comment, i = _read_string(ans, i)
        if key_type(blob).endswith("-cert-v01@openssh.com"):
            continue
        out.append(AgentSigner(sock, blob, comment.decode("utf-8", "replace")))
    return out


async def default_signers() -> list[Signer]:
    """The keys of ssh-agent, then ~/.ssh/id_ed25519, id_ecdsa and id_rsa that have no passphrase."""
    out: list[Signer] = list(await agent_signers())
    seen = {s.public_blob for s in out}
    for name in ("id_ed25519", "id_ecdsa", "id_rsa"):
        path = Path.home() / ".ssh" / name
        try:
            s = load_key(path)
        except (OSError, ValueError, TypeError):
            continue
        if s.public_blob not in seen:
            seen.add(s.public_blob)
            out.append(s)
    return out


async def sign_proof(signer: Signer, msg: bytes) -> bytes:
    """Sign msg as a TRP key proof: an sshsig blob with SHA-512, under NAMESPACE."""
    digest = hashlib.sha512(msg).digest()
    data = MAGIC + ssh_string(NAMESPACE.encode()) + ssh_string(b"") + ssh_string(b"sha512") + ssh_string(digest)
    sig = await signer.sign(data)
    return (
        MAGIC
        + struct.pack(">I", 1)
        + ssh_string(signer.public_blob)
        + ssh_string(NAMESPACE.encode())
        + ssh_string(b"")
        + ssh_string(b"sha512")
        + ssh_string(sig)
    )
