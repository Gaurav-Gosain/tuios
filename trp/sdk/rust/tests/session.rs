//! Session tests against a scripted QUIC server: input across a server
//! restart, and a stream of a family the client does not take.

use std::process::Command;
use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::Arc;
use std::time::Duration;

use rustls::pki_types::pem::PemObject;
use rustls::pki_types::{CertificateDer, PrivateKeyDer};
use tokio::io::BufReader;
use tuios_trp::frame::{self, Family, FrameType};
use tuios_trp::messages::{Error as ErrorMsg, ErrorCode, Input, InputAck, StreamOpen, Welcome};
use tuios_trp::transport::{spki_of_cert, ALPN};
use tuios_trp::{load_key, Client, ConnectOptions, InputLog, Pin, Signer};

static NEXT: AtomicU32 = AtomicU32::new(0);

struct Fake {
    ep: quinn::Endpoint,
    pin: Pin,
    signer: Arc<dyn Signer>,
    dir: std::path::PathBuf,
}

impl Drop for Fake {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.dir);
    }
}

fn run(cmd: &mut Command) {
    let out = cmd.output().expect("run a helper");
    assert!(out.status.success(), "{cmd:?}: {}", String::from_utf8_lossy(&out.stderr));
}

impl Fake {
    fn start() -> Fake {
        let dir = std::env::temp_dir().join(format!("trp-rust-fake-{}-{}", std::process::id(), NEXT.fetch_add(1, Ordering::SeqCst)));
        std::fs::create_dir_all(&dir).unwrap();
        let (key, cert) = (dir.join("tls.key"), dir.join("tls.crt"));
        run(Command::new("openssl")
            .args(["req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-days", "1", "-subj", "/CN=trp-test"])
            .arg("-keyout")
            .arg(&key)
            .arg("-out")
            .arg(&cert));
        run(Command::new("ssh-keygen").args(["-q", "-t", "ed25519", "-N", "", "-C", "test", "-f"]).arg(dir.join("id")));
        let signer = load_key(dir.join("id")).unwrap();
        let certs: Vec<CertificateDer> = CertificateDer::pem_file_iter(&cert).unwrap().map(|c| c.unwrap()).collect();
        let pin = Pin::of_spki(spki_of_cert(&certs[0]).unwrap());
        let key = PrivateKeyDer::from_pem_file(&key).unwrap();
        // The provider the client uses (transport.rs).
        #[allow(deprecated)]
        let provider = Arc::new(rustls::crypto::ring::default_provider());
        let mut tls = rustls::ServerConfig::builder_with_provider(provider)
            .with_protocol_versions(&[&rustls::version::TLS13])
            .unwrap()
            .with_no_client_auth()
            .with_single_cert(certs, key)
            .unwrap();
        tls.alpn_protocols = vec![ALPN.to_vec()];
        let crypto = quinn::crypto::rustls::QuicServerConfig::try_from(tls).unwrap();
        let ep = quinn::Endpoint::server(quinn::ServerConfig::with_crypto(Arc::new(crypto)), "127.0.0.1:0".parse().unwrap()).unwrap();
        Fake { ep, pin, signer, dir }
    }

    /// Connects a client and answers its Hello and Auth with welcome.
    async fn connect(&self, welcome: Welcome, resume_token: Vec<u8>) -> (Client, quinn::Connection, quinn::SendStream) {
        let port = self.ep.local_addr().unwrap().port();
        let mut opts = ConnectOptions::new(self.pin).signers(vec![self.signer.clone()]);
        opts.resume_token = resume_token;
        opts.timeout = Duration::from_secs(10);
        opts.heartbeat = Duration::from_secs(60);
        let client = tokio::spawn(async move { Client::connect(&format!("tuios://127.0.0.1:{port}"), opts).await });
        let conn = self.ep.accept().await.unwrap().await.unwrap();
        let (mut w, r) = conn.accept_bi().await.unwrap();
        let mut r = BufReader::new(r);
        for want in [FrameType::STREAM_OPEN, FrameType::HELLO, FrameType::AUTH] {
            let f = frame::read(&mut r).await.unwrap().unwrap();
            assert!(f.is(want), "frame type {} where {want} was due", f.typ);
        }
        w.write_all(&frame::encode_message(&welcome)).await.unwrap();
        let c = client.await.unwrap().unwrap();
        (c, conn, w)
    }
}

async fn accept_input(conn: &quinn::Connection) -> (quinn::SendStream, BufReader<quinn::RecvStream>) {
    let (w, r) = conn.accept_bi().await.unwrap();
    let mut r = BufReader::new(r);
    let f = frame::read(&mut r).await.unwrap().unwrap();
    let op: StreamOpen = f.decode().unwrap();
    assert_eq!(op.family, Family::INPUT);
    (w, r)
}

async fn next_input(r: &mut BufReader<quinn::RecvStream>) -> Input {
    let f = tokio::time::timeout(Duration::from_secs(5), frame::read(r)).await.unwrap().unwrap().unwrap();
    assert!(f.is(FrameType::INPUT));
    f.decode().unwrap()
}

fn welcome(session: u8, resumed: bool) -> Welcome {
    Welcome {
        session_id: vec![session; 16],
        resume_token: vec![1, 2, 3],
        resumed,
        ..Default::default()
    }
}

/// Types two keys, gets an ack for the first, and cuts the connection.
async fn cut_after_two_keys(fake: &Fake, log: &InputLog) -> Vec<u8> {
    let (c, conn, _ctl) = fake.connect(welcome(0xa, false), vec![]).await;
    let mut inp = c.open_input("p1", 0, log.clone()).await.unwrap();
    let (mut w, mut r) = accept_input(&conn).await;
    inp.send(b"a").await.unwrap();
    inp.send(b"b").await.unwrap();
    assert_eq!(next_input(&mut r).await.seq, 1);
    assert_eq!(next_input(&mut r).await.seq, 2);
    w.write_all(&frame::encode_message(&InputAck { seq: 1 })).await.unwrap();
    inp.wait_acked(1, Duration::from_secs(5)).await.unwrap();
    let token = c.resume_token().to_vec();
    conn.close(0u32.into(), b"");
    c.close().await;
    token
}

#[tokio::test]
async fn held_input_starts_again_from_seq_1_on_a_new_session() {
    let (one, two) = (Fake::start(), Fake::start());
    let log = InputLog::new();
    let token = cut_after_two_keys(&one, &log).await;
    // The server restarted: it no longer holds the session.
    let (c, conn, _ctl) = two.connect(welcome(0xb, false), token).await;
    assert!(!c.resumed());
    let mut inp = c.open_input("p1", 0, log.clone()).await.unwrap();
    let (_w, mut r) = accept_input(&conn).await;
    let held = next_input(&mut r).await;
    assert_eq!(held.seq, 1, "the held input keeps its old seq");
    assert_eq!(held.data, b"b");
    assert_eq!(inp.send(b"c").await.unwrap(), 2);
}

#[tokio::test]
async fn held_input_keeps_its_seq_when_the_session_is_resumed() {
    let fake = Fake::start();
    let log = InputLog::new();
    let token = cut_after_two_keys(&fake, &log).await;
    let (c, conn, _ctl) = fake.connect(welcome(0xa, true), token).await;
    let mut inp = c.open_input("p1", 0, log.clone()).await.unwrap();
    let (_w, mut r) = accept_input(&conn).await;
    assert_eq!(next_input(&mut r).await.seq, 2);
    assert_eq!(inp.send(b"c").await.unwrap(), 3);
}

#[tokio::test]
async fn a_stream_of_a_family_the_client_does_not_take_is_closed_both_ways() {
    let fake = Fake::start();
    let (_c, conn, _ctl) = fake.connect(welcome(0xa, false), vec![]).await;
    let (mut w, r) = conn.open_bi().await.unwrap();
    let mut b = frame::encode_message(&StreamOpen {
        family: Family::TRANSFER,
        ..Default::default()
    });
    b.extend(vec![0u8; 4096]);
    w.write_all(&b).await.unwrap();
    let mut r = BufReader::new(r);
    let f = tokio::time::timeout(Duration::from_secs(5), frame::read(&mut r)).await.unwrap().unwrap().unwrap();
    let e: ErrorMsg = f.decode().unwrap();
    let stopped = tokio::time::timeout(Duration::from_secs(3), w.stopped()).await;
    assert!(matches!(stopped, Ok(Ok(Some(_)))), "the client did not stop the stream: {stopped:?}");
    // Spec 4.1: the receiver of an unknown family sends Error with code PROTOCOL.
    assert_eq!(e.code, ErrorCode::PROTOCOL);
}
