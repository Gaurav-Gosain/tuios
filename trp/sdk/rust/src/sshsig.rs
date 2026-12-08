//! SSH key proofs for TRP authentication (section 5.3 of the spec).
//!
//! A proof is an sshsig blob (PROTOCOL.sshsig in OpenSSH) with the namespace
//! "tuios-trp-auth" over the TLS exporter value of the connection. Keys come
//! from OpenSSH private key files or from a running ssh-agent.

use std::future::Future;
use std::path::{Path, PathBuf};
use std::pin::Pin;
use std::sync::Arc;

use base64::Engine;
use sha2::{Digest, Sha256, Sha512};
use ssh_encoding::Encode;
use ssh_key::PrivateKey;

use crate::error::{Error, Result};

/// The sshsig namespace of a TRP key proof.
pub const NAMESPACE: &str = "tuios-trp-auth";
const MAGIC: &[u8] = b"SSHSIG";

/// A future that a [Signer] returns.
pub type SignFuture<'a> = Pin<Box<dyn Future<Output = Result<Vec<u8>>> + Send + 'a>>;

/// A key that can make an SSH signature.
pub trait Signer: Send + Sync {
    /// The SSH wire form of the public key.
    fn public_blob(&self) -> &[u8];
    /// Where the key is from, for a log.
    fn comment(&self) -> &str;
    /// Returns the SSH signature blob of data: a format string and the
    /// signature. An RSA key signs with rsa-sha2-512.
    fn sign<'a>(&'a self, data: &'a [u8]) -> SignFuture<'a>;
}

pub(crate) fn put_string(b: &mut Vec<u8>, s: &[u8]) {
    b.extend_from_slice(&(s.len() as u32).to_be_bytes());
    b.extend_from_slice(s);
}

fn read_string(b: &[u8], i: usize) -> Result<(&[u8], usize)> {
    let bad = || Error::Key("a truncated SSH string".into());
    let n = u32::from_be_bytes(b.get(i..i + 4).ok_or_else(bad)?.try_into().unwrap()) as usize;
    let s = b.get(i + 4..i + 4 + n).ok_or_else(bad)?;
    Ok((s, i + 4 + n))
}

/// The key type named in a public key blob, such as "ssh-ed25519".
pub fn key_type(public_blob: &[u8]) -> String {
    read_string(public_blob, 0)
        .map(|(s, _)| String::from_utf8_lossy(s).into_owned())
        .unwrap_or_default()
}

/// The SHA256 fingerprint of a public key, as ssh-keygen -l prints it.
pub fn fingerprint(public_blob: &[u8]) -> String {
    "SHA256:".to_string() + &base64::engine::general_purpose::STANDARD_NO_PAD.encode(Sha256::digest(public_blob))
}

/// A signer for a private key held in this process.
pub struct KeySigner {
    key: PrivateKey,
    blob: Vec<u8>,
    comment: String,
}

impl KeySigner {
    /// Wraps a decrypted private key.
    pub fn new(key: PrivateKey, comment: impl Into<String>) -> Result<Self> {
        if key.is_encrypted() {
            return Err(Error::Key("the key is encrypted: load it with a passphrase".into()));
        }
        let mut blob = Vec::new();
        key.public_key()
            .key_data()
            .encode(&mut blob)
            .map_err(|e| Error::Key(e.to_string()))?;
        Ok(KeySigner {
            key,
            blob,
            comment: comment.into(),
        })
    }
}

impl Signer for KeySigner {
    fn public_blob(&self) -> &[u8] {
        &self.blob
    }

    fn comment(&self) -> &str {
        &self.comment
    }

    fn sign<'a>(&'a self, data: &'a [u8]) -> SignFuture<'a> {
        Box::pin(async move {
            let sig: ssh_key::Signature =
                signature::Signer::try_sign(&self.key, data).map_err(|e| Error::Key(format!("the key cannot sign: {e}")))?;
            let mut out = Vec::new();
            sig.encode(&mut out).map_err(|e| Error::Key(e.to_string()))?;
            Ok(out)
        })
    }
}

/// Loads an OpenSSH private key file that has no passphrase.
pub fn load_key(path: impl AsRef<Path>) -> Result<Arc<dyn Signer>> {
    let path = path.as_ref();
    let key = PrivateKey::read_openssh_file(path).map_err(|e| Error::Key(format!("{}: {e}", path.display())))?;
    Ok(Arc::new(KeySigner::new(key, path.display().to_string())?))
}

/// Loads an OpenSSH private key file and decrypts it with passphrase.
pub fn load_key_with_passphrase(path: impl AsRef<Path>, passphrase: impl AsRef<[u8]>) -> Result<Arc<dyn Signer>> {
    let path = path.as_ref();
    let mut key = PrivateKey::read_openssh_file(path).map_err(|e| Error::Key(format!("{}: {e}", path.display())))?;
    if key.is_encrypted() {
        key = key
            .decrypt(passphrase)
            .map_err(|e| Error::Key(format!("{}: {e}", path.display())))?;
    }
    Ok(Arc::new(KeySigner::new(key, path.display().to_string())?))
}

const AGENT_REQUEST_IDENTITIES: u8 = 11;
const AGENT_IDENTITIES_ANSWER: u8 = 12;
const AGENT_SIGN_REQUEST: u8 = 13;
const AGENT_SIGN_RESPONSE: u8 = 14;
const AGENT_RSA_SHA2_512: u32 = 4;

#[cfg(unix)]
async fn agent_call(sock: &Path, msg: &[u8]) -> Result<Vec<u8>> {
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    let mut s = tokio::net::UnixStream::connect(sock).await?;
    let mut req = Vec::with_capacity(msg.len() + 4);
    put_string(&mut req, msg);
    s.write_all(&req).await?;
    let n = s.read_u32().await? as usize;
    if n > 256 << 10 {
        return Err(Error::Key("the ssh-agent answer is too long".into()));
    }
    let mut ans = vec![0u8; n];
    s.read_exact(&mut ans).await?;
    Ok(ans)
}

#[cfg(not(unix))]
async fn agent_call(_sock: &Path, _msg: &[u8]) -> Result<Vec<u8>> {
    Err(Error::Key("this SDK reaches ssh-agent only on a Unix socket".into()))
}

/// A signer for a key held by ssh-agent.
pub struct AgentSigner {
    sock: PathBuf,
    blob: Vec<u8>,
    comment: String,
}

impl Signer for AgentSigner {
    fn public_blob(&self) -> &[u8] {
        &self.blob
    }

    fn comment(&self) -> &str {
        &self.comment
    }

    fn sign<'a>(&'a self, data: &'a [u8]) -> SignFuture<'a> {
        Box::pin(async move {
            let flags = if key_type(&self.blob) == "ssh-rsa" { AGENT_RSA_SHA2_512 } else { 0 };
            let mut req = vec![AGENT_SIGN_REQUEST];
            put_string(&mut req, &self.blob);
            put_string(&mut req, data);
            req.extend_from_slice(&flags.to_be_bytes());
            let ans = agent_call(&self.sock, &req).await?;
            if ans.first() != Some(&AGENT_SIGN_RESPONSE) {
                return Err(Error::Key("ssh-agent refused to sign".into()));
            }
            Ok(read_string(&ans, 1)?.0.to_vec())
        })
    }
}

/// Lists the keys of the ssh-agent at sock, or at SSH_AUTH_SOCK. It returns
/// no keys when no agent runs. It leaves out certificates.
pub async fn agent_signers(sock: Option<&Path>) -> Vec<Arc<dyn Signer>> {
    let sock = match sock {
        Some(s) => s.to_path_buf(),
        None => match std::env::var_os("SSH_AUTH_SOCK") {
            Some(s) if !s.is_empty() => PathBuf::from(s),
            _ => return Vec::new(),
        },
    };
    let Ok(ans) = agent_call(&sock, &[AGENT_REQUEST_IDENTITIES]).await else {
        return Vec::new();
    };
    if ans.first() != Some(&AGENT_IDENTITIES_ANSWER) || ans.len() < 5 {
        return Vec::new();
    }
    let count = u32::from_be_bytes(ans[1..5].try_into().unwrap()).min(64);
    let mut out: Vec<Arc<dyn Signer>> = Vec::new();
    let mut i = 5;
    for _ in 0..count {
        let Ok((blob, j)) = read_string(&ans, i) else { break };
        let Ok((comment, k)) = read_string(&ans, j) else { break };
        i = k;
        if key_type(blob).ends_with("-cert-v01@openssh.com") {
            continue;
        }
        out.push(Arc::new(AgentSigner {
            sock: sock.clone(),
            blob: blob.to_vec(),
            comment: String::from_utf8_lossy(comment).into_owned(),
        }));
    }
    out
}

/// The keys of ssh-agent, then ~/.ssh/id_ed25519, id_ecdsa and id_rsa that
/// have no passphrase.
pub async fn default_signers() -> Vec<Arc<dyn Signer>> {
    let mut out = agent_signers(None).await;
    let Some(home) = std::env::var_os("HOME") else {
        return out;
    };
    for name in ["id_ed25519", "id_ecdsa", "id_rsa"] {
        let Ok(s) = load_key(Path::new(&home).join(".ssh").join(name)) else {
            continue;
        };
        if !out.iter().any(|o| o.public_blob() == s.public_blob()) {
            out.push(s);
        }
    }
    out
}

/// Signs msg as a TRP key proof: an sshsig blob with SHA-512, under
/// [NAMESPACE].
pub async fn sign_proof(signer: &dyn Signer, msg: &[u8]) -> Result<Vec<u8>> {
    let digest = Sha512::digest(msg);
    let mut data = MAGIC.to_vec();
    put_string(&mut data, NAMESPACE.as_bytes());
    put_string(&mut data, b"");
    put_string(&mut data, b"sha512");
    put_string(&mut data, &digest);
    let sig = signer.sign(&data).await?;
    let mut out = MAGIC.to_vec();
    out.extend_from_slice(&1u32.to_be_bytes());
    put_string(&mut out, signer.public_blob());
    put_string(&mut out, NAMESPACE.as_bytes());
    put_string(&mut out, b"");
    put_string(&mut out, b"sha512");
    put_string(&mut out, &sig);
    Ok(out)
}
