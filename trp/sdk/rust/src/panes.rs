//! Pane output and input.
//!
//! Two ways reach a pane:
//!
//! - [PaneStream] runs the stream-pane verb of the daemon on a TRP daemon
//!   stream. It carries the output of one pane and takes input for it, and it
//!   resumes from its last offset on a new connection. This is the way that
//!   works with tuios version 1, for any pane.
//! - [PaneOutput] and [InputStream] are the pane-output and input streams of
//!   TRP (sections 7.1 and 7.4 of the spec). tuios opens pane-output streams
//!   inside the attach of a full client, so an SDK sees them only from a
//!   server that opens them on its own.

use std::collections::VecDeque;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use serde_json::{json, Map, Value};
use tokio::io::{AsyncBufReadExt, AsyncReadExt, BufReader};
use tokio::sync::watch;

use crate::error::{Error, Result};
use crate::frame::{self, FrameType};
use crate::messages::{Input, InputAck, PaneOutputHeader, StreamOpen};

/// The most bytes of one stream-pane frame from the daemon.
pub const MAX_STREAM_FRAME: usize = 16 << 20;
/// The most bytes of one Input frame, and of one stream-pane I frame.
pub const MAX_INPUT: usize = 64 << 10;
/// How many bytes of output a [PaneStream] keeps in [PaneStream::text].
pub const MAX_TEXT: usize = 4 << 20;

fn io_err(e: impl std::fmt::Display) -> Error {
    Error::Io(e.to_string())
}

/// One frame of a stream-pane stream (docs/protocol-verbs.md).
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum PaneFrame {
    /// The whole pane: bytes that paint it on a fresh terminal of cols by rows.
    Snapshot { seq: u64, cols: u16, rows: u16, data: Vec<u8> },
    /// Output of the pane. seq is the offset after the last byte of data.
    Output { seq: u64, data: Vec<u8> },
    /// The pane changed size at seq.
    Resize { seq: u64, cols: u16, rows: u16 },
    /// The daemon refused a frame, or a lease ended. The stream goes on.
    Error { code: String, message: String },
    /// The id of the first history row of the next Snapshot.
    History { row_id: u64 },
    /// The stream ended: the program exited, the window closed, or the read
    /// was refused.
    Exit { reason: String },
    /// A frame type this SDK does not know.
    Unknown { typ: u8, payload: Vec<u8> },
}

fn short(t: u8) -> Error {
    Error::Protocol(format!("stream-pane frame {:?} is too short", t as char))
}

fn parse_pane_frame(t: u8, p: Vec<u8>) -> Result<PaneFrame> {
    let u64_at = |i: usize| u64::from_be_bytes(p[i..i + 8].try_into().unwrap());
    let u16_at = |i: usize| u16::from_be_bytes(p[i..i + 2].try_into().unwrap());
    Ok(match t {
        b'S' => {
            if p.len() < 12 {
                return Err(short(t));
            }
            PaneFrame::Snapshot {
                seq: u64_at(0),
                cols: u16_at(8),
                rows: u16_at(10),
                data: p[12..].to_vec(),
            }
        }
        b'O' => {
            if p.len() < 8 {
                return Err(short(t));
            }
            PaneFrame::Output {
                seq: u64_at(0),
                data: p[8..].to_vec(),
            }
        }
        b'R' => {
            if p.len() < 12 {
                return Err(short(t));
            }
            PaneFrame::Resize {
                seq: u64_at(0),
                cols: u16_at(8),
                rows: u16_at(10),
            }
        }
        b'H' => {
            if p.len() < 8 {
                return Err(short(t));
            }
            PaneFrame::History { row_id: u64_at(0) }
        }
        b'E' => {
            let v: Value = serde_json::from_slice(&p).unwrap_or(Value::Null);
            let text = |k: &str| v.get(k).and_then(Value::as_str).map(str::to_owned);
            PaneFrame::Error {
                code: text("code").unwrap_or_default(),
                message: text("message").unwrap_or_else(|| String::from_utf8_lossy(&p).into_owned()),
            }
        }
        b'X' => PaneFrame::Exit {
            reason: String::from_utf8_lossy(&p).into_owned(),
        },
        _ => PaneFrame::Unknown { typ: t, payload: p },
    })
}

/// The params of the stream-pane verb that [crate::Client::stream_pane] sends.
#[derive(Clone, Debug, Default)]
pub struct StreamPaneOptions {
    /// The session of the pane. None means the session of the target URI.
    pub session: Option<String>,
    /// With boot_id, resume at this offset of an earlier stream of the pane.
    pub from_seq: Option<u64>,
    /// The boot_id of the stream that from_seq came from.
    pub boot_id: Option<String>,
    /// Other params of the verb, such as lease_cols and lease_rows.
    pub extra: Map<String, Value>,
}

/// One pane streamed with the stream-pane verb.
pub struct PaneStream {
    /// The reply of the verb.
    pub info: Value,
    /// The window id of the pane.
    pub window: String,
    /// "resume" when the stream continues at from_seq, "snapshot" when it
    /// starts with a Snapshot.
    pub mode: String,
    /// The boot_id of the daemon, for a resume.
    pub boot_id: String,
    /// The offset after the last byte read.
    pub seq: u64,
    pub cols: u16,
    pub rows: u16,
    /// The reason of the Exit frame, once one came.
    pub exit: Option<String>,
    text: Vec<u8>,
    r: BufReader<quinn::RecvStream>,
    s: quinn::SendStream,
}

impl PaneStream {
    pub(crate) async fn start(mut s: quinn::SendStream, r: quinn::RecvStream, params: Value) -> Result<PaneStream> {
        let req = json!({ "id": 1, "verb": "stream-pane", "params": params });
        let mut line = serde_json::to_vec(&req).map_err(io_err)?;
        line.push(b'\n');
        s.write_all(&line).await.map_err(io_err)?;
        let mut r = BufReader::new(r);
        let mut reply = String::new();
        if r.read_line(&mut reply).await.map_err(io_err)? == 0 {
            return Err(Error::StreamRefused {
                message: "the daemon stream ended before the stream-pane reply".into(),
                error: None,
            });
        }
        let reply: Value = serde_json::from_str(&reply).map_err(|e| Error::Protocol(format!("the stream-pane reply is not JSON: {e}")))?;
        if let Some(err) = reply.get("error").filter(|e| !e.is_null()) {
            let message = err
                .get("message")
                .and_then(Value::as_str)
                .map(str::to_owned)
                .unwrap_or_else(|| err.to_string());
            let _ = s.reset(0u32.into());
            return Err(Error::StreamRefused {
                message,
                error: Some(err.clone()),
            });
        }
        let info = reply.get("result").cloned().unwrap_or(Value::Null);
        let text = |k: &str| info.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
        let num = |k: &str| info.get(k).and_then(Value::as_u64).unwrap_or(0);
        Ok(PaneStream {
            window: text("window"),
            mode: text("mode"),
            boot_id: text("boot_id"),
            seq: num("seq"),
            cols: num("cols") as u16,
            rows: num("rows") as u16,
            exit: None,
            text: Vec::new(),
            info,
            r,
            s,
        })
    }

    /// The options that resume this stream on another connection: the next
    /// byte is the one after the last byte read, with no snapshot, when the
    /// daemon still holds it.
    pub fn resume_options(&self) -> StreamPaneOptions {
        StreamPaneOptions {
            session: self.info.get("session").and_then(Value::as_str).map(str::to_owned),
            from_seq: Some(self.seq),
            boot_id: Some(self.boot_id.clone()),
            extra: Map::new(),
        }
    }

    /// The bytes read since the last Snapshot, the Snapshot included, at
    /// most the last [MAX_TEXT] bytes.
    pub fn text(&self) -> &[u8] {
        &self.text
    }

    fn keep(&mut self, data: &[u8]) {
        self.text.extend_from_slice(data);
        if self.text.len() > MAX_TEXT {
            let cut = self.text.len() - MAX_TEXT;
            self.text.drain(..cut);
        }
    }

    async fn read_frame(&mut self) -> Result<Option<PaneFrame>> {
        if self.exit.is_some() {
            return Ok(None);
        }
        let mut head = [0u8; 5];
        match self.r.read_exact(&mut head).await {
            Ok(_) => {}
            Err(e) if e.kind() == std::io::ErrorKind::UnexpectedEof => return Ok(None),
            Err(e) => return Err(io_err(e)),
        }
        let n = u32::from_be_bytes(head[1..].try_into().unwrap()) as usize;
        if n > MAX_STREAM_FRAME {
            return Err(Error::Protocol(format!("a stream-pane frame of {n} bytes is too long")));
        }
        let mut payload = vec![0u8; n];
        self.r.read_exact(&mut payload).await.map_err(io_err)?;
        let f = parse_pane_frame(head[0], payload)?;
        match &f {
            PaneFrame::Snapshot { seq, cols, rows, data } => {
                (self.seq, self.cols, self.rows) = (*seq, *cols, *rows);
                self.text.clear();
                let data = data.clone();
                self.keep(&data);
            }
            PaneFrame::Output { seq, data } => {
                self.seq = *seq;
                let data = data.clone();
                self.keep(&data);
            }
            PaneFrame::Resize { seq, cols, rows } => (self.seq, self.cols, self.rows) = (*seq, *cols, *rows),
            PaneFrame::Exit { reason } => self.exit = Some(reason.clone()),
            _ => {}
        }
        Ok(Some(f))
    }

    /// Reads the next frame. It returns None at the end of the stream.
    pub async fn next(&mut self, timeout: Option<Duration>) -> Result<Option<PaneFrame>> {
        match timeout {
            None => self.read_frame().await,
            Some(t) => tokio::time::timeout(t, self.read_frame())
                .await
                .map_err(|_| Error::Timeout("no stream-pane frame came in time".into()))?,
        }
    }

    /// Reads until the bytes since the last Snapshot hold needle. It returns
    /// those bytes.
    pub async fn expect(&mut self, needle: impl AsRef<[u8]>, timeout: Duration) -> Result<Vec<u8>> {
        let needle = needle.as_ref().to_vec();
        let run = async {
            while !contains(&self.text, &needle) {
                if self.read_frame().await?.is_none() {
                    return Err(Error::closed(format!(
                        "the pane stream ended before {:?} appeared",
                        String::from_utf8_lossy(&needle)
                    )));
                }
            }
            Ok(self.text.clone())
        };
        tokio::time::timeout(timeout, run)
            .await
            .map_err(|_| Error::Timeout(format!("{:?} did not appear in the pane in time", String::from_utf8_lossy(&needle))))?
    }

    async fn frame(&mut self, t: u8, payload: &[u8]) -> Result<()> {
        let mut b = Vec::with_capacity(payload.len() + 5);
        b.push(t);
        b.extend_from_slice(&(payload.len() as u32).to_be_bytes());
        b.extend_from_slice(payload);
        self.s.write_all(&b).await.map_err(io_err)
    }

    /// Types data into the pane. Longer data goes in more than one frame.
    pub async fn write(&mut self, data: impl AsRef<[u8]>) -> Result<()> {
        for chunk in data.as_ref().chunks(MAX_INPUT) {
            self.frame(b'I', chunk).await?;
        }
        Ok(())
    }

    /// Holds the pane at most cols by rows. Send it again every 10 seconds.
    /// 0, 0 ends the lease.
    pub async fn lease(&mut self, cols: u16, rows: u16) -> Result<()> {
        let mut p = cols.to_be_bytes().to_vec();
        p.extend_from_slice(&rows.to_be_bytes());
        self.frame(b'L', &p).await
    }

    /// Says if the pane is on the screen: 0 hidden, 1 shown, 2 shown with the
    /// focus.
    pub async fn shown(&mut self, state: u8) -> Result<()> {
        self.frame(b'F', &[state]).await
    }

    /// Ends the stream.
    pub fn close(mut self) {
        let _ = self.s.finish();
        let _ = self.r.get_mut().stop(0u32.into());
    }
}

fn contains(hay: &[u8], needle: &[u8]) -> bool {
    needle.is_empty() || hay.windows(needle.len()).any(|w| w == needle)
}

/// A pane-output stream of TRP (section 7.1).
pub struct PaneOutput {
    pub pane: String,
    /// The offset after the last byte read.
    pub seq: u64,
    /// The server no longer held the bytes that the client asked for.
    pub gap: bool,
    /// VT bytes that draw the screen at the first seq, or empty.
    pub replay: Vec<u8>,
    /// The attach id of StreamOpen.transfer.
    pub attach: u64,
    r: BufReader<quinn::RecvStream>,
    _s: quinn::SendStream,
}

impl PaneOutput {
    pub(crate) async fn open(op: &StreamOpen, s: quinn::SendStream, mut r: BufReader<quinn::RecvStream>) -> Result<PaneOutput> {
        let f = frame::read(&mut r).await.map_err(io_err)?;
        let Some(f) = f.filter(|f| f.is(FrameType::PANE_OUTPUT_HEADER)) else {
            return Err(Error::Protocol("a pane-output stream does not start with PaneOutputHeader".into()));
        };
        let h: PaneOutputHeader = f.decode()?;
        Ok(PaneOutput {
            pane: h.pane,
            seq: h.seq,
            gap: h.gap,
            replay: h.replay,
            attach: op.transfer,
            r,
            _s: s,
        })
    }

    /// Returns the next output bytes, or None at the end of the stream.
    pub async fn read(&mut self) -> Result<Option<Vec<u8>>> {
        loop {
            let f = match frame::read(&mut self.r).await {
                Ok(Some(f)) => f,
                Ok(None) => return Ok(None),
                Err(e) if e.kind() == std::io::ErrorKind::InvalidData => return Err(Error::Protocol(e.to_string())),
                Err(_) => return Ok(None),
            };
            if !f.is(FrameType::PANE_OUTPUT) {
                continue;
            }
            self.seq += f.body.len() as u64;
            return Ok(Some(f.body));
        }
    }

    /// Reads until the output holds needle. Returns what it read.
    pub async fn expect(&mut self, needle: impl AsRef<[u8]>, timeout: Duration) -> Result<Vec<u8>> {
        let needle = needle.as_ref().to_vec();
        let mut buf = Vec::new();
        let run = async {
            while !contains(&buf, &needle) {
                match self.read().await? {
                    Some(b) => buf.extend_from_slice(&b),
                    None => return Err(Error::closed("the pane-output stream ended")),
                }
            }
            Ok(())
        };
        tokio::time::timeout(timeout, run)
            .await
            .map_err(|_| Error::Timeout("the pane output did not come in time".into()))??;
        Ok(buf)
    }

    /// Stops reading the stream.
    pub fn close(mut self) {
        let _ = self.r.get_mut().stop(0u32.into());
    }
}

#[derive(Default)]
struct LogState {
    next_seq: u64,
    held: VecDeque<Input>,
    bytes: usize,
    // The session the seqs count in. Seqs start at 1 in each session
    // (section 7.4).
    session: Option<Vec<u8>>,
}

/// The input of one pane: each Input is kept until the server acknowledges
/// it (section 7.4). A log outlives its connection: open the input stream
/// of a resumed session with the same log, and the held input goes first.
///
/// A full log refuses new input and keeps the old: the seqs of the held
/// inputs have no hole, and a server ends a stream whose seq skips ahead.
#[derive(Clone)]
pub struct InputLog {
    state: Arc<Mutex<LogState>>,
    acked: Arc<watch::Sender<u64>>,
}

impl Default for InputLog {
    fn default() -> Self {
        Self::new()
    }
}

impl InputLog {
    /// The most Input frames a log keeps.
    pub const MAX_HELD: usize = 4096;
    /// The most bytes of input a log keeps, when it holds more than one Input.
    pub const MAX_HELD_BYTES: usize = 4 << 20;

    pub fn new() -> Self {
        InputLog {
            state: Arc::new(Mutex::new(LogState {
                next_seq: 1,
                held: VecDeque::new(),
                bytes: 0,
                session: None,
            })),
            acked: Arc::new(watch::channel(0).0),
        }
    }

    /// Numbers data and keeps it for the next input stream. It returns
    /// Error::InputFull, and takes nothing, when the log is full.
    pub fn add(&self, data: &[u8]) -> Result<Input> {
        let mut st = self.state.lock().unwrap();
        let n = st.held.len();
        if n >= Self::MAX_HELD || (n > 0 && st.bytes + data.len() > Self::MAX_HELD_BYTES) {
            return Err(Error::InputFull);
        }
        let inp = Input {
            seq: st.next_seq,
            data: data.to_vec(),
        };
        st.next_seq += 1;
        st.bytes += inp.data.len();
        st.held.push_back(inp.clone());
        Ok(inp)
    }

    /// Ties the log to a session. When the session is another one (the
    /// server did not resume it), the held inputs are numbered again from 1.
    pub(crate) fn bind(&self, session: &[u8]) {
        let mut st = self.state.lock().unwrap();
        let old = st.session.replace(session.to_vec());
        if old.is_none() || old.as_deref() == Some(session) {
            return;
        }
        for (i, inp) in st.held.iter_mut().enumerate() {
            inp.seq = i as u64 + 1;
        }
        st.next_seq = st.held.len() as u64 + 1;
        self.acked.send_replace(0);
    }

    fn ack(&self, seq: u64) {
        let mut st = self.state.lock().unwrap();
        if seq <= *self.acked.borrow() {
            return;
        }
        st.held.retain(|i| i.seq > seq);
        st.bytes = st.held.iter().map(|i| i.data.len()).sum();
        self.acked.send_replace(seq);
    }

    /// The highest seq the server acknowledged.
    pub fn acked(&self) -> u64 {
        *self.acked.borrow()
    }

    /// The Input frames that wait for an ack.
    pub fn held(&self) -> Vec<Input> {
        self.state.lock().unwrap().held.iter().cloned().collect()
    }
}

/// An input stream of TRP: Input frames out, InputAck frames back.
pub struct InputStream {
    pub log: InputLog,
    s: quinn::SendStream,
    ended: watch::Receiver<bool>,
    task: tokio::task::JoinHandle<()>,
}

impl InputStream {
    pub(crate) async fn open(mut s: quinn::SendStream, r: quinn::RecvStream, log: InputLog) -> Result<InputStream> {
        for inp in log.held() {
            s.write_all(&frame::encode_message(&inp)).await.map_err(io_err)?;
        }
        let (tx, ended) = watch::channel(false);
        let acks = log.clone();
        let task = tokio::spawn(async move {
            let mut r = BufReader::new(r);
            while let Ok(Some(f)) = frame::read(&mut r).await {
                if f.is(FrameType::INPUT_ACK) {
                    if let Ok(a) = f.decode::<InputAck>() {
                        acks.ack(a.seq);
                    }
                }
            }
            tx.send_replace(true);
        });
        Ok(InputStream { log, s, ended, task })
    }

    /// Sends data to the pane. It returns the seq of the Input. When the
    /// stream fails, the log keeps the Input for the next input stream. It
    /// returns Error::InputFull when the log is full: the stream stays good.
    pub async fn send(&mut self, data: impl AsRef<[u8]>) -> Result<u64> {
        let data = data.as_ref();
        if data.len() > MAX_INPUT {
            return Err(Error::Invalid("an Input holds at most 64 KiB".into()));
        }
        let inp = self.log.add(data)?;
        if *self.ended.borrow() {
            return Err(Error::closed("the input stream ended; open a new one to send the held input"));
        }
        self.s.write_all(&frame::encode_message(&inp)).await.map_err(io_err)?;
        Ok(inp.seq)
    }

    /// Waits until the server acknowledged every Input up to seq.
    pub async fn wait_acked(&self, seq: u64, timeout: Duration) -> Result<()> {
        let mut acked = self.log.acked.subscribe();
        let mut ended = self.ended.clone();
        let run = async {
            loop {
                if *acked.borrow_and_update() >= seq {
                    return Ok(());
                }
                if *ended.borrow_and_update() {
                    return Err(Error::closed("the input stream ended before the ack"));
                }
                tokio::select! {
                    _ = acked.changed() => {}
                    _ = ended.changed() => {}
                }
            }
        };
        tokio::time::timeout(timeout, run)
            .await
            .map_err(|_| Error::Timeout(format!("input {seq} was not acknowledged in time")))?
    }

    /// Ends the stream. The log keeps the input that waits for an ack.
    pub fn close(mut self) {
        let _ = self.s.finish();
        self.task.abort();
    }
}
