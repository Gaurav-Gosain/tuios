//! The QUIC carrier of TRP (section 2 of the spec), on quinn and rustls.
//!
//! The client checks the server key against a pin, the SHA-256 of its DER
//! SubjectPublicKeyInfo, and refuses a server that does not agree to ALPN
//! tuios/1. TLS still checks the CertificateVerify signature with that key.
//!
//! Version 1 of this SDK does not build the TCP fallback of section 2.3.

use std::fmt;
use std::net::SocketAddr;
use std::str::FromStr;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use std::time::Duration;

use base64::Engine;
use rustls::client::danger::{HandshakeSignatureValid, ServerCertVerified, ServerCertVerifier};
use rustls::crypto::{verify_tls13_signature_with_raw_key, CryptoProvider};
use rustls::pki_types::{CertificateDer, ServerName, SubjectPublicKeyInfoDer, UnixTime};
use rustls::{DigitallySignedStruct, SignatureScheme};
use sha2::{Digest, Sha256};

use crate::error::{Error, Result};

/// The ALPN value of TRP version 1.
pub const ALPN: &[u8] = b"tuios/1";
/// The port of a tuios:// URI that names none.
pub const DEFAULT_PORT: u16 = 7878;
/// The TLS server name the client sends. The pin, not the name, authenticates.
pub const SERVER_NAME: &str = "tuios";

/// The pin of a server key: the SHA-256 of its DER SubjectPublicKeyInfo.
#[derive(Clone, Copy, PartialEq, Eq, Hash)]
pub struct Pin(pub [u8; 32]);

impl Pin {
    /// The pin of a DER SubjectPublicKeyInfo.
    pub fn of_spki(spki: &[u8]) -> Pin {
        Pin(Sha256::digest(spki).into())
    }

    /// The pin of a node id: the 32-byte Ed25519 key of a server.
    pub fn of_node(node: &[u8]) -> Pin {
        let mut spki = ED25519_SPKI_PREFIX.to_vec();
        spki.extend_from_slice(node);
        Pin::of_spki(&spki)
    }
}

/// The DER SubjectPublicKeyInfo of an Ed25519 key is this prefix and the key.
const ED25519_SPKI_PREFIX: [u8; 12] = [0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00];

impl FromStr for Pin {
    type Err = Error;

    /// Reads a pin in its text form, SHA256: and 43 base64 characters.
    fn from_str(s: &str) -> Result<Pin> {
        let bad = || Error::Invalid("a pin is SHA256: and 43 base64 characters".into());
        let rest = s.strip_prefix("SHA256:").ok_or_else(bad)?;
        if rest.len() != 43 {
            return Err(bad());
        }
        let raw = base64::engine::general_purpose::STANDARD_NO_PAD.decode(rest).map_err(|_| bad())?;
        Ok(Pin(raw.try_into().map_err(|_| bad())?))
    }
}

impl fmt::Display for Pin {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "SHA256:{}", base64::engine::general_purpose::STANDARD_NO_PAD.encode(self.0))
    }
}

impl fmt::Debug for Pin {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        fmt::Display::fmt(self, f)
    }
}

/// Reads one DER element at the start of b. Returns its tag, the whole
/// element and the rest of b.
fn der_element(b: &[u8]) -> Option<(u8, &[u8], &[u8])> {
    let tag = *b.first()?;
    let first = *b.get(1)? as usize;
    let (len, head) = if first < 0x80 {
        (first, 2)
    } else {
        let n = first & 0x7f;
        if n == 0 || n > 4 {
            return None;
        }
        let mut len = 0usize;
        for i in 0..n {
            len = (len << 8) | *b.get(2 + i)? as usize;
        }
        (len, 2 + n)
    };
    let end = head.checked_add(len)?;
    if b.len() < end {
        return None;
    }
    Some((tag, &b[..end], &b[end..]))
}

fn der_contents(el: &[u8]) -> &[u8] {
    let first = el[1] as usize;
    let head = if first < 0x80 { 2 } else { 2 + (first & 0x7f) };
    &el[head..]
}

/// Returns the DER SubjectPublicKeyInfo of an X.509 certificate.
pub fn spki_of_cert(cert: &[u8]) -> Option<&[u8]> {
    let (tag, cert_el, _) = der_element(cert)?;
    if tag != 0x30 {
        return None;
    }
    let (tag, tbs, _) = der_element(der_contents(cert_el))?;
    if tag != 0x30 {
        return None;
    }
    let mut rest = der_contents(tbs);
    // version [0] EXPLICIT, optional.
    if rest.first() == Some(&0xa0) {
        rest = der_element(rest)?.2;
    }
    // serialNumber, signature, issuer, validity, subject.
    for _ in 0..5 {
        rest = der_element(rest)?.2;
    }
    let (tag, spki, _) = der_element(rest)?;
    (tag == 0x30).then_some(spki)
}

#[derive(Debug)]
struct PinVerifier {
    pin: Pin,
    provider: Arc<CryptoProvider>,
    mismatch: Arc<AtomicBool>,
}

impl ServerCertVerifier for PinVerifier {
    fn verify_server_cert(
        &self,
        end_entity: &CertificateDer<'_>,
        _intermediates: &[CertificateDer<'_>],
        _server_name: &ServerName<'_>,
        _ocsp: &[u8],
        _now: UnixTime,
    ) -> std::result::Result<ServerCertVerified, rustls::Error> {
        let Some(spki) = spki_of_cert(end_entity) else {
            self.mismatch.store(true, Ordering::SeqCst);
            return Err(rustls::Error::General("the server certificate holds no key".into()));
        };
        let got = Pin::of_spki(spki);
        // Compare all 32 bytes, with no early exit.
        let diff = got.0.iter().zip(self.pin.0.iter()).fold(0u8, |acc, (a, b)| acc | (a ^ b));
        if diff != 0 {
            self.mismatch.store(true, Ordering::SeqCst);
            return Err(rustls::Error::General("the server key does not match the pin".into()));
        }
        Ok(ServerCertVerified::assertion())
    }

    fn verify_tls12_signature(
        &self,
        _message: &[u8],
        _cert: &CertificateDer<'_>,
        _dss: &DigitallySignedStruct,
    ) -> std::result::Result<HandshakeSignatureValid, rustls::Error> {
        Err(rustls::Error::General("TRP needs TLS 1.3".into()))
    }

    fn verify_tls13_signature(
        &self,
        message: &[u8],
        cert: &CertificateDer<'_>,
        dss: &DigitallySignedStruct,
    ) -> std::result::Result<HandshakeSignatureValid, rustls::Error> {
        let spki = spki_of_cert(cert).ok_or_else(|| rustls::Error::General("the server certificate holds no key".into()))?;
        let spki = SubjectPublicKeyInfoDer::from(spki);
        verify_tls13_signature_with_raw_key(message, &spki, dss, &self.provider.signature_verification_algorithms)
    }

    fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
        self.provider.signature_verification_algorithms.supported_schemes()
    }
}

/// An open QUIC connection to a TRP server.
pub struct Connection {
    pub endpoint: quinn::Endpoint,
    pub conn: quinn::Connection,
}

/// Opens a QUIC connection to addr and checks the server key against pin.
pub async fn dial(addr: SocketAddr, pin: Pin, server_name: &str, timeout: Duration) -> Result<Connection> {
    #[allow(deprecated)]
    let provider = Arc::new(rustls::crypto::ring::default_provider());
    let mismatch = Arc::new(AtomicBool::new(false));
    let verifier = Arc::new(PinVerifier {
        pin,
        provider: provider.clone(),
        mismatch: mismatch.clone(),
    });
    let mut tls = rustls::ClientConfig::builder_with_provider(provider)
        .with_protocol_versions(&[&rustls::version::TLS13])
        .map_err(|e| Error::Invalid(e.to_string()))?
        .dangerous()
        .with_custom_certificate_verifier(verifier)
        .with_no_client_auth();
    tls.alpn_protocols = vec![ALPN.to_vec()];
    let quic = quinn::crypto::rustls::QuicClientConfig::try_from(tls).map_err(|e| Error::Invalid(e.to_string()))?;
    let mut cfg = quinn::ClientConfig::new(Arc::new(quic));
    let mut tc = quinn::TransportConfig::default();
    tc.max_idle_timeout(Some(Duration::from_secs(60).try_into().unwrap()));
    tc.keep_alive_interval(Some(Duration::from_secs(15)));
    cfg.transport_config(Arc::new(tc));
    let bind: SocketAddr = if addr.is_ipv4() {
        "0.0.0.0:0".parse().unwrap()
    } else {
        "[::]:0".parse().unwrap()
    };
    let endpoint = quinn::Endpoint::client(bind)?;
    let connecting = endpoint
        .connect_with(cfg, addr, server_name)
        .map_err(|e| Error::Invalid(e.to_string()))?;
    let conn = match tokio::time::timeout(timeout, connecting).await {
        Err(_) => return Err(Error::Timeout(format!("no TRP server answered on {addr} over QUIC"))),
        Ok(Err(e)) => {
            if mismatch.load(Ordering::SeqCst) {
                return Err(Error::PinMismatch("the server key does not match the pin".into()));
            }
            return Err(Error::Io(format!("the QUIC handshake with {addr} failed: {e}")));
        }
        Ok(Ok(c)) => c,
    };
    let alpn = conn
        .handshake_data()
        .and_then(|h| h.downcast::<quinn::crypto::rustls::HandshakeData>().ok())
        .and_then(|h| h.protocol);
    if alpn.as_deref() != Some(ALPN) {
        conn.close(1u32.into(), b"the server did not agree to protocol tuios/1");
        return Err(Error::PinMismatch("the server did not agree to protocol tuios/1".into()));
    }
    Ok(Connection { endpoint, conn })
}

/// The TLS exporter value of RFC 8446 section 7.5, with no context.
pub fn export_keying_material(conn: &quinn::Connection, label: &str, len: usize) -> Result<Vec<u8>> {
    let mut out = vec![0u8; len];
    conn.export_keying_material(&mut out, label.as_bytes(), b"")
        .map_err(|_| Error::Protocol("the TLS exporter is not ready".into()))?;
    Ok(out)
}
