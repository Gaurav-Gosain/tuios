//! The TRP client: session setup, verbs, events and streams.
//!
//! ```no_run
//! # async fn run() -> tuios_trp::Result<()> {
//! use tuios_trp::{Client, ConnectOptions};
//! let pin = "SHA256:...".parse()?;
//! let c = Client::connect("tuios://host/work", ConnectOptions::new(pin)).await?;
//! let sessions = c.call("list-sessions", None).await?;
//! c.close().await;
//! # Ok(()) }
//! ```

use std::collections::HashMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use serde_json::{Map, Value};
use tokio::io::BufReader;
use tokio::sync::{mpsc, oneshot, watch};
use tokio::task::JoinHandle;

use crate::error::{Error, Result};
use crate::frame::{self, Family, Frame, FrameType};
use crate::messages::{Auth, AuthResult, ErrorCode, Event, Hello, PaneSeq, Ping, Pong, StreamOpen, Verb, VerbResult, Welcome};
use crate::panes::{InputLog, InputStream, PaneOutput, PaneStream, StreamPaneOptions};
use crate::sshsig::{self, Signer};
use crate::transport::{self, Pin, DEFAULT_PORT, SERVER_NAME};
use crate::wire::Message;

/// The version of this SDK.
pub const VERSION: &str = env!("CARGO_PKG_VERSION");
/// The protocol version in Hello.
pub const PROTOCOL_VERSION: u64 = 1;
/// The TLS exporter label of the key proof.
pub const EXPORTER_LABEL: &str = "EXPORTER-tuios-auth";
/// The length of the exporter value.
pub const EXPORTER_LEN: usize = 32;
/// The most Auth frames a server takes on one connection.
pub const MAX_AUTH_TRIES: usize = 8;
/// How often each peer sends Ping (section 10).
pub const HEARTBEAT_INTERVAL: Duration = Duration::from_secs(15);
/// After this many intervals with no frame, the link is dead.
pub const HEARTBEAT_MISSES: u32 = 2;
/// Caps bit 0: screen state.
pub const CAP_STATE_SYNC: u64 = 1;

/// The build string in Hello.
pub fn build() -> String {
    format!("tuios-trp-rust/{VERSION}")
}

/// Reads tuios://host[:port]/session, host:port or host. Returns the host,
/// the port and the session.
pub fn parse_target(target: &str) -> Result<(String, u16, String)> {
    let rest = match target.split_once("://") {
        Some(("tuios", r)) => r,
        Some(_) => return Err(Error::Invalid(format!("{target:?} is not a tuios:// URI"))),
        None => target,
    };
    let (hostport, session) = rest.split_once('/').unwrap_or((rest, ""));
    let (host, port) = if let Some(h) = hostport.strip_prefix('[') {
        let (h, after) = h
            .split_once(']')
            .ok_or_else(|| Error::Invalid(format!("{target:?} has a bad IPv6 host")))?;
        (h, after.strip_prefix(':'))
    } else {
        match hostport.split_once(':') {
            Some((h, p)) => (h, Some(p)),
            None => (hostport, None),
        }
    };
    if host.is_empty() {
        return Err(Error::Invalid(format!("{target:?} names no host")));
    }
    let port = match port {
        Some(p) => p.parse().map_err(|_| Error::Invalid(format!("{target:?} has a bad port")))?,
        None => DEFAULT_PORT,
    };
    Ok((host.to_string(), port, session.trim_matches('/').to_string()))
}

/// How [Client::connect] connects.
#[derive(Clone)]
pub struct ConnectOptions {
    /// The pin of the server key.
    pub pin: Pin,
    /// The keys to prove, in order. None means the keys of ssh-agent and the
    /// default key files.
    pub signers: Option<Vec<Arc<dyn Signer>>>,
    /// Hello.build.
    pub build: String,
    /// Hello.caps.
    pub caps: u64,
    /// The resume token of an earlier session, to resume it (section 7.2).
    pub resume_token: Vec<u8>,
    /// The output offset the client holds per pane, for a resume.
    pub panes: Vec<(String, u64)>,
    /// The limit of the whole session setup.
    pub timeout: Duration,
    /// How often the client sends Ping. The link is dead after two intervals
    /// with no frame from the server.
    pub heartbeat: Duration,
    /// How long a verb waits for its result.
    pub verb_timeout: Duration,
    /// The TLS server name.
    pub server_name: String,
}

impl ConnectOptions {
    /// The defaults, with the server key pin.
    pub fn new(pin: Pin) -> Self {
        ConnectOptions {
            pin,
            signers: None,
            build: build(),
            caps: 0,
            resume_token: Vec::new(),
            panes: Vec::new(),
            timeout: Duration::from_secs(60),
            heartbeat: HEARTBEAT_INTERVAL,
            verb_timeout: Duration::from_secs(60),
            server_name: SERVER_NAME.to_string(),
        }
    }

    /// Proves these keys only.
    pub fn signers(mut self, signers: Vec<Arc<dyn Signer>>) -> Self {
        self.signers = Some(signers);
        self
    }

    /// Asks to resume the session of client, with its token. panes are the
    /// offsets the client holds of the pane-output streams.
    pub fn resume(mut self, client: &Client, panes: Vec<(String, u64)>) -> Self {
        self.resume_token = client.resume_token().to_vec();
        self.panes = panes;
        self
    }
}

#[derive(Default)]
struct State {
    pending: HashMap<u64, oneshot::Sender<Result<VerbResult>>>,
    events_tx: HashMap<u64, mpsc::UnboundedSender<Event>>,
    events_rx: HashMap<u64, mpsc::UnboundedReceiver<Event>>,
    pings: HashMap<u64, oneshot::Sender<Duration>>,
    ping_seq: u64,
    rtt: Option<Duration>,
    close_error: Option<Error>,
}

struct Inner {
    endpoint: quinn::Endpoint,
    conn: quinn::Connection,
    host: String,
    port: u16,
    session: String,
    session_id: Vec<u8>,
    resume_token: Vec<u8>,
    resumed: bool,
    caps: u64,
    principal: String,
    node: Vec<u8>,
    key_fingerprint: String,
    verb_timeout: Duration,
    ctl: tokio::sync::Mutex<quinn::SendStream>,
    ids: AtomicU64,
    state: Mutex<State>,
    last_recv: Mutex<Instant>,
    closed: watch::Sender<bool>,
    pane_tx: mpsc::UnboundedSender<PaneOutput>,
    pane_rx: tokio::sync::Mutex<mpsc::UnboundedReceiver<PaneOutput>>,
    tasks: Mutex<Vec<JoinHandle<()>>>,
}

struct Guard(Arc<Inner>);

impl Drop for Guard {
    fn drop(&mut self) {
        if !*self.0.closed.borrow() {
            self.0.conn.close(0u32.into(), b"");
            self.0.fail(Error::closed("the client closed the connection"));
        }
        for t in self.0.tasks.lock().unwrap().drain(..) {
            t.abort();
        }
    }
}

/// A TRP session with a tuios server. Clones share the session, which ends
/// when the last clone drops or on [Client::close].
#[derive(Clone)]
pub struct Client {
    inner: Arc<Inner>,
    _guard: Arc<Guard>,
}

fn now_ns() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_nanos() as u64)
        .unwrap_or(0)
}

fn close_error(conn: &quinn::Connection) -> Error {
    match conn.close_reason() {
        Some(quinn::ConnectionError::ApplicationClosed(c)) => {
            let code = c.error_code.into_inner();
            let reason = String::from_utf8_lossy(&c.reason).into_owned();
            let mut message = format!("the server closed the connection (code {code})");
            if !reason.is_empty() {
                message += &format!(": {reason}");
            }
            Error::Closed {
                message,
                code: Some(code),
                reason,
            }
        }
        Some(quinn::ConnectionError::LocallyClosed) => Error::closed("the client closed the connection"),
        Some(e) => Error::closed(format!("the connection to the server ended: {e}")),
        None => Error::closed("the connection to the server ended"),
    }
}

impl Client {
    /// Connects to target, checks the server key against the pin and proves
    /// an SSH key.
    pub async fn connect(target: &str, opts: ConnectOptions) -> Result<Client> {
        let (host, port, session) = parse_target(target)?;
        let signers = match &opts.signers {
            Some(s) => s.clone(),
            None => sshsig::default_signers().await,
        };
        if signers.is_empty() {
            return Err(Error::NotAuthorized("no SSH key to prove: start ssh-agent or give a key".into()));
        }
        let addr = tokio::net::lookup_host((host.as_str(), port))
            .await?
            .next()
            .ok_or_else(|| Error::Invalid(format!("{host} has no address")))?;
        let tc = transport::dial(addr, opts.pin, &opts.server_name, opts.timeout.min(Duration::from_secs(10))).await?;
        let setup = handshake(&tc.conn, &signers, &opts);
        let (ctl_w, ctl_r, wel, fp) = match tokio::time::timeout(opts.timeout, setup).await {
            Ok(Ok(v)) => v,
            Ok(Err(e)) => {
                tc.conn.close(0u32.into(), b"");
                return Err(e);
            }
            Err(_) => {
                tc.conn
                    .close((ErrorCode::TIMEOUT as u32).into(), b"the session setup took too long");
                return Err(Error::Timeout("the session setup took too long".into()));
            }
        };
        let (pane_tx, pane_rx) = mpsc::unbounded_channel();
        let inner = Arc::new(Inner {
            endpoint: tc.endpoint,
            conn: tc.conn,
            host,
            port,
            session,
            session_id: wel.session_id,
            resume_token: wel.resume_token,
            resumed: wel.resumed,
            caps: wel.caps,
            principal: wel.principal,
            node: wel.node,
            key_fingerprint: fp,
            verb_timeout: opts.verb_timeout,
            ctl: tokio::sync::Mutex::new(ctl_w),
            ids: AtomicU64::new(1),
            state: Mutex::new(State::default()),
            last_recv: Mutex::new(Instant::now()),
            closed: watch::channel(false).0,
            pane_tx,
            pane_rx: tokio::sync::Mutex::new(pane_rx),
            tasks: Mutex::new(Vec::new()),
        });
        let tasks = vec![
            tokio::spawn(read_control(inner.clone(), ctl_r)),
            tokio::spawn(beat(inner.clone(), opts.heartbeat)),
            tokio::spawn(accept_streams(inner.clone())),
        ];
        inner.tasks.lock().unwrap().extend(tasks);
        Ok(Client {
            _guard: Arc::new(Guard(inner.clone())),
            inner,
        })
    }

    /// The host of the target.
    pub fn host(&self) -> &str {
        &self.inner.host
    }

    /// The port of the target.
    pub fn port(&self) -> u16 {
        self.inner.port
    }

    /// The session named in the target URI, or empty.
    pub fn session(&self) -> &str {
        &self.inner.session
    }

    /// The 16-byte id of the TRP session.
    pub fn session_id(&self) -> &[u8] {
        &self.inner.session_id
    }

    /// The token for the next resume.
    pub fn resume_token(&self) -> &[u8] {
        &self.inner.resume_token
    }

    /// True when the server continued an earlier session.
    pub fn resumed(&self) -> bool {
        self.inner.resumed
    }

    /// The caps the server turned on.
    pub fn caps(&self) -> u64 {
        self.inner.caps
    }

    /// The fingerprint of the key the server accepted, as the server says it.
    pub fn principal(&self) -> &str {
        &self.inner.principal
    }

    /// The server's node id from Welcome, checked against the pin. Empty when
    /// the server sent none.
    pub fn node(&self) -> &[u8] {
        &self.inner.node
    }

    /// The fingerprint of the key this client proved.
    pub fn key_fingerprint(&self) -> &str {
        &self.inner.key_fingerprint
    }

    /// The round trip of the last Ping of the heartbeat.
    pub fn rtt(&self) -> Option<Duration> {
        self.inner.state.lock().unwrap().rtt
    }

    /// True once the session ended.
    pub fn is_closed(&self) -> bool {
        *self.inner.closed.borrow()
    }

    /// Waits until the session ends. Returns why.
    pub async fn wait_closed(&self) -> Error {
        let mut rx = self.inner.closed.subscribe();
        let _ = rx.wait_for(|c| *c).await;
        self.inner.close_reason()
    }

    /// Ends the session and closes the connection.
    pub async fn close(&self) {
        if !self.is_closed() {
            self.inner.conn.close(0u32.into(), b"");
            self.inner.fail(Error::closed("the client closed the connection"));
        }
        for t in self.inner.tasks.lock().unwrap().drain(..) {
            t.abort();
        }
        let _ = tokio::time::timeout(Duration::from_secs(1), self.inner.endpoint.wait_idle()).await;
    }

    /// Pings the server on the control stream. Returns the round trip.
    pub async fn ping(&self, timeout: Duration) -> Result<Duration> {
        let (tx, rx) = oneshot::channel();
        let seq = {
            let mut st = self.inner.state.lock().unwrap();
            st.ping_seq += 1;
            let seq = st.ping_seq;
            st.pings.insert(seq, tx);
            seq
        };
        let sent = self.inner.send(&frame::encode_message(&Ping { seq, time: now_ns() })).await;
        let res = match sent {
            Err(e) => Err(e),
            Ok(()) => match tokio::time::timeout(timeout, rx).await {
                Err(_) => Err(Error::Timeout("the server did not answer the ping in time".into())),
                Ok(Err(_)) => Err(self.inner.close_reason()),
                Ok(Ok(d)) => Ok(d),
            },
        };
        self.inner.state.lock().unwrap().pings.remove(&seq);
        res
    }

    /// Sends one verb and returns its raw VerbResult.
    pub async fn verb(&self, name: &str, params: Option<&Value>) -> Result<VerbResult> {
        let id = self.inner.ids.fetch_add(1, Ordering::SeqCst);
        self.send_verb(id, name, params).await
    }

    async fn send_verb(&self, id: u64, name: &str, params: Option<&Value>) -> Result<VerbResult> {
        let (tx, rx) = oneshot::channel();
        {
            let mut st = self.inner.state.lock().unwrap();
            if let Some(e) = &st.close_error {
                return Err(e.clone());
            }
            st.pending.insert(id, tx);
        }
        let body = match params {
            Some(p) if !p.is_null() => serde_json::to_vec(p).map_err(|e| Error::Invalid(e.to_string()))?,
            _ => Vec::new(),
        };
        let v = Verb {
            id,
            name: name.to_string(),
            params: body,
        };
        let res = match self.inner.send(&frame::encode_message(&v)).await {
            Err(e) => Err(e),
            Ok(()) => match tokio::time::timeout(self.inner.verb_timeout, rx).await {
                Err(_) => Err(Error::Timeout(format!("{name}: no result in time"))),
                Ok(Err(_)) => Err(self.inner.close_reason()),
                Ok(Ok(r)) => r,
            },
        };
        self.inner.state.lock().unwrap().pending.remove(&id);
        res
    }

    /// Sends one verb and returns its result as JSON. A failed verb is
    /// [Error::Verb].
    pub async fn call(&self, name: &str, params: Option<&Value>) -> Result<Value> {
        let res = self.verb(name, params).await?;
        verb_value(name, &res)
    }

    /// Subscribes to events, with the params of the subscribe verb.
    pub async fn subscribe(&self, params: Option<&Value>) -> Result<EventStream> {
        let id = self.inner.ids.fetch_add(1, Ordering::SeqCst);
        self.inner.events_tx(id);
        let res = match self
            .send_verb(id, "subscribe", params)
            .await
            .and_then(|r| verb_value("subscribe", &r))
        {
            Ok(v) => v,
            Err(e) => {
                let mut st = self.inner.state.lock().unwrap();
                st.events_tx.remove(&id);
                st.events_rx.remove(&id);
                return Err(e);
            }
        };
        let rx = self
            .inner
            .state
            .lock()
            .unwrap()
            .events_rx
            .remove(&id)
            .expect("the event queue of a subscribe");
        Ok(EventStream { result: res, rx })
    }

    /// Opens a stream and sends its StreamOpen frame.
    pub async fn open_stream(&self, open: &StreamOpen) -> Result<(quinn::SendStream, quinn::RecvStream)> {
        if let Some(e) = self.inner.state.lock().unwrap().close_error.clone() {
            return Err(e);
        }
        let (mut s, r) = self.inner.conn.open_bi().await.map_err(|_| self.inner.close_reason())?;
        s.write_all(&frame::encode_message(open))
            .await
            .map_err(|e| Error::Io(e.to_string()))?;
        Ok((s, r))
    }

    /// Opens a daemon stream: one connection to the local socket of the
    /// daemon, both ways (section 4.1).
    pub async fn open_daemon(&self) -> Result<(quinn::SendStream, quinn::RecvStream)> {
        self.open_stream(&StreamOpen {
            family: Family::DAEMON,
            ..Default::default()
        })
        .await
    }

    /// Streams one pane with the stream-pane verb, on a daemon stream. The
    /// PaneStream gives the output of the pane and takes input for it.
    pub async fn stream_pane(&self, window: &str, opts: StreamPaneOptions) -> Result<PaneStream> {
        let mut p = Map::new();
        p.insert("window".into(), Value::from(window));
        let session = opts.session.clone().unwrap_or_else(|| self.inner.session.clone());
        if !session.is_empty() {
            p.insert("session".into(), Value::from(session));
        }
        if let Some(seq) = opts.from_seq {
            p.insert("from_seq".into(), Value::from(seq));
        }
        if let Some(b) = &opts.boot_id {
            p.insert("boot_id".into(), Value::from(b.as_str()));
        }
        p.extend(opts.extra);
        let (s, r) = self.open_daemon().await?;
        PaneStream::start(s, r, Value::Object(p)).await
    }

    /// Waits for the next pane-output stream the server opens (section 7.1).
    pub async fn next_pane_output(&self, timeout: Duration) -> Result<PaneOutput> {
        let mut rx = self.inner.pane_rx.lock().await;
        match tokio::time::timeout(timeout, rx.recv()).await {
            Err(_) => Err(Error::Timeout("the server opened no pane-output stream in time".into())),
            Ok(None) => Err(self.inner.close_reason()),
            Ok(Some(po)) => Ok(po),
        }
    }

    /// Opens an input stream for pane (section 7.4). The Input frames that
    /// log holds with no ack go first.
    pub async fn open_input(&self, pane: &str, attach: u64, log: InputLog) -> Result<InputStream> {
        let (s, r) = self
            .open_stream(&StreamOpen {
                family: Family::INPUT,
                pane: pane.to_string(),
                transfer: attach,
                ..Default::default()
            })
            .await?;
        log.bind(&self.inner.session_id);
        InputStream::open(s, r, log).await
    }
}

fn verb_value(name: &str, res: &VerbResult) -> Result<Value> {
    let result = if res.result.is_empty() {
        None
    } else {
        Some(serde_json::from_slice::<Value>(&res.result).map_err(|e| Error::Protocol(format!("{name}: the result is not JSON: {e}")))?)
    };
    if !res.error.is_empty() {
        return Err(Error::Verb {
            verb: name.to_string(),
            message: res.error.clone(),
            result,
        });
    }
    Ok(result.unwrap_or(Value::Null))
}

/// The events of one subscribe call, in order.
pub struct EventStream {
    /// The result of the subscribe verb.
    pub result: Value,
    rx: mpsc::UnboundedReceiver<Event>,
}

impl EventStream {
    /// Waits for the next event. None means the stream ended.
    pub async fn next(&mut self, timeout: Option<Duration>) -> Result<Option<Event>> {
        match timeout {
            None => Ok(self.rx.recv().await),
            Some(t) => tokio::time::timeout(t, self.rx.recv())
                .await
                .map_err(|_| Error::Timeout("no event came in time".into())),
        }
    }
}

type Handshake = (quinn::SendStream, BufReader<quinn::RecvStream>, Welcome, String);

async fn handshake(conn: &quinn::Connection, signers: &[Arc<dyn Signer>], opts: &ConnectOptions) -> Result<Handshake> {
    let (mut w, r) = conn.open_bi().await.map_err(|e| Error::Io(e.to_string()))?;
    let mut r = BufReader::new(r);
    let hello = Hello {
        version: PROTOCOL_VERSION,
        caps: opts.caps,
        resume_token: opts.resume_token.clone(),
        panes: opts.panes.iter().map(|(p, s)| PaneSeq { pane: p.clone(), seq: *s }).collect(),
        build: opts.build.clone(),
        ..Default::default()
    };
    let mut first = frame::encode_message(&StreamOpen {
        family: Family::CONTROL,
        ..Default::default()
    });
    first.extend(frame::encode_message(&hello));
    w.write_all(&first).await.map_err(|e| Error::Io(e.to_string()))?;
    let msg = transport::export_keying_material(conn, EXPORTER_LABEL, EXPORTER_LEN)?;
    let mut refusals: Vec<String> = Vec::new();
    for signer in signers.iter().take(MAX_AUTH_TRIES) {
        let proof = sshsig::sign_proof(signer.as_ref(), &msg).await?;
        w.write_all(&frame::encode_message(&Auth {
            sig: proof,
            ..Default::default()
        }))
        .await
        .map_err(|e| Error::Io(e.to_string()))?;
        loop {
            let f = match frame::read(&mut r).await {
                Ok(Some(f)) => f,
                Ok(None) | Err(_) => return Err(handshake_closed(conn).await),
            };
            if f.is(FrameType::VERB_RESULT) {
                continue;
            }
            if f.is(FrameType::AUTH_RESULT) {
                let ar: AuthResult = f.decode()?;
                ar.check_limits()?;
                refusals.push(ar.message);
                break;
            }
            if f.is(FrameType::WELCOME) {
                let mut wel: Welcome = f.decode()?;
                if wel.session_id.len() != 16 {
                    conn.close((ErrorCode::PROTOCOL as u32).into(), b"a session id that is not 16 bytes");
                    return Err(Error::Protocol("the server sent a session id that is not 16 bytes".into()));
                }
                match check_node(&wel.node, &opts.pin) {
                    Ok(node) => wel.node = node,
                    Err(e) => {
                        conn.close((ErrorCode::PROTOCOL as u32).into(), e.to_string().as_bytes());
                        return Err(e);
                    }
                }
                let fp = sshsig::fingerprint(signer.public_blob());
                return Ok((w, r, wel, fp));
            }
            conn.close((ErrorCode::PROTOCOL as u32).into(), b"a frame out of order");
            return Err(Error::Protocol(format!(
                "the server sent frame type {} during the handshake",
                f.typ
            )));
        }
    }
    let why = refusals.last().cloned().unwrap_or_else(|| "no key was tried".into());
    Err(Error::NotAuthorized(format!("the server accepted none of the keys: {why}")))
}

/// Checks Welcome.node against the pin that the transport checked (section
/// 5.2 of the spec). Returns the node id, or an empty one when the server sent
/// none. A node id that is not 32 bytes is [Error::Protocol], one that gives
/// another pin is [Error::PinMismatch].
pub fn check_node(node: &[u8], pin: &Pin) -> Result<Vec<u8>> {
    if node.is_empty() {
        return Ok(Vec::new());
    }
    if node.len() != 32 {
        return Err(Error::Protocol("the server sent a node id that is not 32 bytes".into()));
    }
    if Pin::of_node(node) != *pin {
        return Err(Error::PinMismatch("the node id in Welcome does not match the server key".into()));
    }
    Ok(node.to_vec())
}

async fn handshake_closed(conn: &quinn::Connection) -> Error {
    // The control stream can end just before the close of the connection.
    let _ = tokio::time::timeout(Duration::from_secs(2), conn.closed()).await;
    match close_error(conn) {
        Error::Closed {
            code: Some(c), message, ..
        } if c == ErrorCode::NOT_AUTHORIZED as u64 => Error::NotAuthorized(message),
        e => e,
    }
}

impl Inner {
    fn close_reason(&self) -> Error {
        self.state
            .lock()
            .unwrap()
            .close_error
            .clone()
            .unwrap_or_else(|| close_error(&self.conn))
    }

    fn fail(&self, err: Error) {
        let mut st = self.state.lock().unwrap();
        if st.close_error.is_some() {
            return;
        }
        st.close_error = Some(err.clone());
        for (_, tx) in st.pending.drain() {
            let _ = tx.send(Err(err.clone()));
        }
        st.pings.clear();
        st.events_tx.clear();
        drop(st);
        self.closed.send_replace(true);
    }

    fn touch(&self) {
        *self.last_recv.lock().unwrap() = Instant::now();
    }

    async fn send(&self, b: &[u8]) -> Result<()> {
        if let Some(e) = self.state.lock().unwrap().close_error.clone() {
            return Err(e);
        }
        let mut w = self.ctl.lock().await;
        w.write_all(b).await.map_err(|_| self.close_reason())
    }

    fn events_tx(&self, id: u64) -> mpsc::UnboundedSender<Event> {
        let mut st = self.state.lock().unwrap();
        if let Some(tx) = st.events_tx.get(&id) {
            return tx.clone();
        }
        let (tx, rx) = mpsc::unbounded_channel();
        st.events_tx.insert(id, tx.clone());
        st.events_rx.insert(id, rx);
        tx
    }

    async fn on_control(&self, f: Frame) -> Result<()> {
        if f.is(FrameType::PING) {
            let p: Ping = f.decode()?;
            return self.send(&frame::encode_message(&Pong { seq: p.seq, time: p.time })).await;
        }
        if f.is(FrameType::PONG) {
            let p: Pong = f.decode()?;
            let rtt = Duration::from_nanos(now_ns().saturating_sub(p.time));
            let mut st = self.state.lock().unwrap();
            if p.seq == st.ping_seq {
                st.rtt = Some(rtt);
            }
            if let Some(tx) = st.pings.remove(&p.seq) {
                let _ = tx.send(rtt);
            }
            return Ok(());
        }
        if f.is(FrameType::VERB_RESULT) {
            let res: VerbResult = f.decode()?;
            res.check_limits()?;
            if let Some(tx) = self.state.lock().unwrap().pending.remove(&res.id) {
                let _ = tx.send(Ok(res));
            }
            return Ok(());
        }
        if f.is(FrameType::ERROR) {
            let e: crate::messages::Error = f.decode()?;
            return Err(Error::Closed {
                message: format!("the server ended the session: {}", e.message),
                code: Some(e.code as u64),
                reason: e.message,
            });
        }
        Ok(())
    }
}

async fn read_control(inner: Arc<Inner>, mut r: BufReader<quinn::RecvStream>) {
    let err = loop {
        match frame::read(&mut r).await {
            Ok(Some(f)) => {
                inner.touch();
                if let Err(e) = inner.on_control(f).await {
                    if let Error::Protocol(m) = &e {
                        inner.conn.close((ErrorCode::PROTOCOL as u32).into(), m.as_bytes());
                    }
                    break e;
                }
            }
            Err(e) if e.kind() == std::io::ErrorKind::InvalidData => {
                inner.conn.close((ErrorCode::PROTOCOL as u32).into(), b"a malformed frame");
                break Error::Protocol(format!("the control stream broke: {e}"));
            }
            Ok(None) | Err(_) => {
                // Give the close of the connection time to arrive, for its code.
                let _ = tokio::time::timeout(Duration::from_millis(500), inner.conn.closed()).await;
                break close_error(&inner.conn);
            }
        }
    };
    inner.fail(err);
}

async fn beat(inner: Arc<Inner>, interval: Duration) {
    let mut closed = inner.closed.subscribe();
    loop {
        tokio::select! {
            _ = tokio::time::sleep(interval) => {}
            _ = closed.wait_for(|c| *c) => return,
        }
        if inner.last_recv.lock().unwrap().elapsed() > interval * HEARTBEAT_MISSES {
            inner
                .conn
                .close((ErrorCode::TIMEOUT as u32).into(), b"the server stopped answering");
            inner.fail(Error::closed("the server stopped answering"));
            return;
        }
        let seq = {
            let mut st = inner.state.lock().unwrap();
            st.ping_seq += 1;
            st.ping_seq
        };
        let ping = frame::encode_message(&Ping { seq, time: now_ns() });
        if let Ok(Err(e)) = tokio::time::timeout(interval, inner.send(&ping)).await {
            inner.fail(e);
            return;
        }
    }
}

async fn accept_streams(inner: Arc<Inner>) {
    while let Ok((s, r)) = inner.conn.accept_bi().await {
        tokio::spawn(accept_stream(inner.clone(), s, r));
    }
}

async fn accept_stream(inner: Arc<Inner>, mut s: quinn::SendStream, r: quinn::RecvStream) {
    let mut r = BufReader::new(r);
    let open = match tokio::time::timeout(Duration::from_secs(10), frame::read(&mut r)).await {
        Ok(Ok(Some(f))) if f.is(FrameType::STREAM_OPEN) && f.body.len() <= 256 => {
            f.decode::<StreamOpen>().ok().filter(|o| o.check_limits().is_ok())
        }
        _ => None,
    };
    let Some(open) = open else {
        let _ = s.reset(0u32.into());
        let _ = r.get_mut().stop(0u32.into());
        return;
    };
    match open.family {
        Family::EVENTS => {
            let tx = inner.events_tx(open.transfer);
            while let Ok(Some(f)) = frame::read(&mut r).await {
                if f.is(FrameType::EVENT) {
                    if let Ok(ev) = f.decode::<Event>() {
                        let _ = tx.send(ev);
                    }
                }
            }
            inner.state.lock().unwrap().events_tx.remove(&open.transfer);
        }
        Family::PANE_OUTPUT => {
            if let Ok(po) = PaneOutput::open(&open, s, r).await {
                let _ = inner.pane_tx.send(po);
            }
        }
        _ => {
            // Spec 4.1: Error with code PROTOCOL, then close both sides.
            let e = crate::messages::Error {
                code: ErrorCode::PROTOCOL,
                message: "the client does not take this stream".into(),
            };
            let _ = s.write_all(&frame::encode_message(&e)).await;
            let _ = s.finish();
            let _ = r.get_mut().stop(0u32.into());
        }
    }
}
