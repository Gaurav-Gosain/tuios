//! End-to-end checks of the Rust SDK, run by e2e/tui/trp_rust_test.go.
//!
//! ```sh
//! e2e reference --target URI --pin PIN --key KEY --stranger-key KEY --out FILE [--liar-target URI --liar-pin PIN]
//! e2e tuios     --target URI --pin PIN --key KEY --stranger-key KEY --out FILE
//! ```
//!
//! "reference" runs against a server made of the Go session layer of
//! tuios.dev/trp. "tuios" runs against tuios server --listen and a daemon with
//! session "work" and window "rs". Each check prints a PASS line. The run
//! writes a JSON transcript of what it sent and got to FILE, and exits 1 at
//! the first failed check.
//!
//! Both runs cut the link in the middle: the client talks to the server
//! through a UDP relay in this process, the relay drops every packet, and the
//! client resumes the session through a new relay, as after a network change.

use std::net::SocketAddr;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use serde_json::{json, Value};
use tokio::net::UdpSocket;
use tuios_trp::{load_key, Client, ConnectOptions, Error, InputLog, Pin, StreamPaneOptions};

const WRONG_PIN: &str = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA";
const BEAT: Duration = Duration::from_millis(500);
const WAIT: Duration = Duration::from_secs(15);

struct Check(String);

impl From<Error> for Check {
    fn from(e: Error) -> Self {
        Check(format!("{e:?}"))
    }
}

macro_rules! want {
    ($cond:expr, $($fmt:tt)*) => {
        if !$cond {
            return Err(Check(format!($($fmt)*)));
        }
    };
}

struct Run {
    t0: Instant,
    steps: Vec<Value>,
}

impl Run {
    fn note(&mut self, step: &str, data: Value) {
        let mut v = json!({ "t": (self.t0.elapsed().as_secs_f64() * 1000.0).round() / 1000.0, "step": step });
        if let Value::Object(m) = data {
            v.as_object_mut().unwrap().extend(m);
        }
        self.steps.push(v);
    }

    fn ok(&mut self, name: &str, mut data: Value) {
        data["result"] = Value::from("pass");
        self.note(name, data);
        println!("PASS {name}");
    }
}

/// A UDP relay between the client and the server. cut_up drops the packets
/// to the server and cut_down the packets to the client.
struct Relay {
    addr: SocketAddr,
    cut_up: Arc<AtomicBool>,
    cut_down: Arc<AtomicBool>,
    tasks: Vec<tokio::task::JoinHandle<()>>,
}

impl Relay {
    async fn start(upstream: SocketAddr) -> std::io::Result<Relay> {
        let front = Arc::new(UdpSocket::bind("127.0.0.1:0").await?);
        let back = Arc::new(UdpSocket::bind("127.0.0.1:0").await?);
        back.connect(upstream).await?;
        let addr = front.local_addr()?;
        let (cut_up, cut_down) = (Arc::new(AtomicBool::new(false)), Arc::new(AtomicBool::new(false)));
        let client: Arc<Mutex<Option<SocketAddr>>> = Arc::new(Mutex::new(None));
        let up = {
            let (front, back, cut, client) = (front.clone(), back.clone(), cut_up.clone(), client.clone());
            tokio::spawn(async move {
                let mut buf = vec![0u8; 65536];
                while let Ok((n, from)) = front.recv_from(&mut buf).await {
                    *client.lock().unwrap() = Some(from);
                    if !cut.load(Ordering::SeqCst) {
                        let _ = back.send(&buf[..n]).await;
                    }
                }
            })
        };
        let down = {
            let (front, back, cut, client) = (front.clone(), back.clone(), cut_down.clone(), client.clone());
            tokio::spawn(async move {
                let mut buf = vec![0u8; 65536];
                loop {
                    let Ok(n) = back.recv(&mut buf).await else {
                        // A refused datagram on loopback: go on.
                        tokio::time::sleep(Duration::from_millis(5)).await;
                        continue;
                    };
                    let to = *client.lock().unwrap();
                    if let (false, Some(to)) = (cut.load(Ordering::SeqCst), to) {
                        let _ = front.send_to(&buf[..n], to).await;
                    }
                }
            })
        };
        Ok(Relay {
            addr,
            cut_up,
            cut_down,
            tasks: vec![up, down],
        })
    }

    fn cut(&self) {
        self.cut_up.store(true, Ordering::SeqCst);
        self.cut_down.store(true, Ordering::SeqCst);
    }
}

impl Drop for Relay {
    fn drop(&mut self) {
        for t in &self.tasks {
            t.abort();
        }
    }
}

struct Args {
    mode: String,
    target: String,
    pin: Pin,
    key: String,
    stranger_key: String,
    out: String,
    /// A server whose Welcome names another node id, and its pin.
    liar: Option<(String, Pin)>,
}

fn parse_args() -> Args {
    let mut it = std::env::args().skip(1);
    let mode = it.next().unwrap_or_default();
    let (mut target, mut pin, mut key, mut stranger, mut out) = (None, None, None, None, None);
    let (mut liar_target, mut liar_pin) = (None, None);
    while let Some(a) = it.next() {
        let v = it.next();
        match a.as_str() {
            "--target" => target = v,
            "--pin" => pin = v,
            "--key" => key = v,
            "--stranger-key" => stranger = v,
            "--out" => out = v,
            "--liar-target" => liar_target = v,
            "--liar-pin" => liar_pin = v,
            _ => {}
        }
    }
    let (Some(target), Some(pin), Some(key), Some(stranger_key), Some(out)) = (target, pin, key, stranger, out) else {
        eprintln!("usage: e2e reference|tuios --target URI --pin PIN --key KEY --stranger-key KEY --out FILE");
        std::process::exit(2);
    };
    if mode != "reference" && mode != "tuios" {
        eprintln!("the mode is reference or tuios");
        std::process::exit(2);
    }
    Args {
        mode,
        target,
        pin: pin.parse().expect("a pin"),
        key,
        stranger_key,
        out,
        liar: liar_target.zip(liar_pin.map(|p| p.parse().expect("a pin"))),
    }
}

/// The target with its host and port replaced by addr.
fn via(target: &str, addr: SocketAddr) -> String {
    let (_, _, session) = tuios_trp::parse_target(target).expect("a target");
    format!("tuios://{addr}/{session}")
}

async fn server_addr(target: &str) -> SocketAddr {
    let (host, port, _) = tuios_trp::parse_target(target).expect("a target");
    let addr = tokio::net::lookup_host((host.as_str(), port))
        .await
        .expect("resolve")
        .next()
        .expect("an address");
    addr
}

fn opts(a: &Args, key: &str) -> Result<ConnectOptions, Check> {
    let mut o = ConnectOptions::new(a.pin).signers(vec![load_key(key)?]);
    o.heartbeat = BEAT;
    o.timeout = Duration::from_secs(15);
    Ok(o)
}

/// Waits until the client finds the link dead, after a cut.
async fn wait_dead(run: &mut Run, c: &Client) -> Result<(), Check> {
    let t = Instant::now();
    let why = tokio::time::timeout(WAIT, c.wait_closed())
        .await
        .map_err(|_| Check("the client did not find the cut link dead".into()))?;
    want!(
        why.to_string().contains("stopped answering"),
        "the cut link ended with {why:?}, want the heartbeat to end it"
    );
    run.note(
        "link dead",
        json!({ "after_ms": t.elapsed().as_millis() as u64, "why": why.to_string() }),
    );
    Ok(())
}

async fn refusals(run: &mut Run, a: &Args) -> Result<(), Check> {
    let mut o = opts(a, &a.key)?;
    o.pin = WRONG_PIN.parse()?;
    match Client::connect(&a.target, o).await {
        Err(Error::PinMismatch(m)) => run.ok("wrong pin", json!({ "error": m })),
        Err(e) => return Err(Check(format!("a wrong pin gave {e:?}, want PinMismatch"))),
        Ok(c) => {
            c.close().await;
            return Err(Check("a server key that does not match the pin was trusted".into()));
        }
    }
    match Client::connect(&a.target, opts(a, &a.stranger_key)?).await {
        Err(Error::NotAuthorized(m)) => run.ok("unknown key", json!({ "error": m })),
        Err(e) => return Err(Check(format!("an unknown key gave {e:?}, want NotAuthorized"))),
        Ok(c) => {
            c.close().await;
            return Err(Check("a key that is not in authorized_keys was let in".into()));
        }
    }
    if let Some((target, pin)) = &a.liar {
        let mut o = opts(a, &a.key)?;
        o.pin = *pin;
        match Client::connect(target, o).await {
            Err(Error::PinMismatch(m)) => {
                want!(m.contains("node id"), "the refusal does not name the node id: {m}");
                run.ok("node id that gives another pin", json!({ "error": m }));
            }
            Err(e) => return Err(Check(format!("a node id that gives another pin gave {e:?}, want PinMismatch"))),
            Ok(c) => {
                c.close().await;
                return Err(Check("a Welcome whose node id gives another pin was taken".into()));
            }
        }
    }
    Ok(())
}

fn node_checks(run: &mut Run, a: &Args, c: &Client) -> Result<(), Check> {
    want!(c.node().len() == 32, "the Welcome gave a node id of {} bytes", c.node().len());
    want!(Pin::of_node(c.node()) == a.pin, "the node id does not give the pin");
    run.ok("node id", json!({ "node": hex(c.node()) }));
    Ok(())
}

fn count(hay: &[u8], needle: &[u8]) -> usize {
    hay.windows(needle.len()).filter(|w| *w == needle).count()
}

async fn reference(run: &mut Run, a: &Args) -> Result<(), Check> {
    let up = server_addr(&a.target).await;
    let relay = Relay::start(up).await.map_err(|e| Check(e.to_string()))?;
    let c = Client::connect(&via(&a.target, relay.addr), opts(a, &a.key)?).await?;
    run.note(
        "connected",
        json!({ "session": hex(c.session_id()), "principal": c.principal(), "resumed": c.resumed() }),
    );
    want!(
        c.session_id().len() == 16 && c.principal().starts_with("SHA256:"),
        "the Welcome has no session id or principal"
    );
    want!(!c.resumed(), "a new session says it resumed");
    node_checks(run, a, &c)?;
    want!(
        c.principal() == c.key_fingerprint(),
        "the principal {} is not the key {}",
        c.principal(),
        c.key_fingerprint()
    );

    let params = json!({ "n": 7, "text": "héllo", "list": [1, 2] });
    let got = c.call("echo", Some(&params)).await?;
    want!(got == params, "echo gave {got}, want {params}");
    match c.call("fail", None).await {
        Err(e @ Error::Verb { .. }) => {
            want!(
                e.code() == Some("on_purpose") && e.to_string().contains("on purpose"),
                "the verb error lost its text or code: {e:?}"
            );
            run.note("verb error", json!({ "message": e.to_string(), "code": e.code() }));
        }
        other => return Err(Check(format!("a failed verb gave {other:?}, want Error::Verb"))),
    }
    run.ok("verbs", json!({ "echo": got }));

    let mut es = c.subscribe(Some(&json!({ "types": ["tick"] }))).await?;
    let mut ns = Vec::new();
    while let Some(ev) = es.next(Some(WAIT)).await? {
        want!(ev.r#type == "tick", "an event of type {:?}", ev.r#type);
        let body: Value = serde_json::from_slice(&ev.json).map_err(|e| Check(e.to_string()))?;
        ns.push(body["n"].as_u64().unwrap_or(0));
    }
    want!(ns == [1, 2, 3], "events {ns:?}, want [1, 2, 3]");
    run.ok("events", json!({ "n": ns }));

    c.call("open-pane", Some(&json!({ "pane": "p1" }))).await?;
    let mut po = c.next_pane_output(WAIT).await?;
    want!(po.pane == "p1" && !po.gap, "a pane-output stream for {:?}, gap {}", po.pane, po.gap);
    let log = InputLog::new();
    let mut inp = c.open_input("p1", 0, log.clone()).await?;
    let seq = inp.send("hello from rust").await?;
    inp.wait_acked(seq, WAIT).await?;
    let buf = po.expect("you typed: hello from rust\n", WAIT).await?;
    want!(po.seq == buf.len() as u64, "the pane offset is {}, want {}", po.seq, buf.len());
    run.ok(
        "pane output and input",
        json!({ "output": String::from_utf8_lossy(&buf), "seq": po.seq, "acked": log.acked() }),
    );

    // The server pings every 200 ms and ends a session that is silent for
    // two intervals, so only the Pongs of the client keep the session.
    tokio::time::sleep(Duration::from_millis(1500)).await;
    let got = c.call("echo", Some(&json!({ "after": "sleep" }))).await?;
    want!(
        got == json!({ "after": "sleep" }) && !c.is_closed(),
        "the session did not live through 1.5 s of server pings"
    );
    let rtt = c.ping(Duration::from_secs(5)).await?;
    want!(rtt < Duration::from_secs(1), "the round trip of a ping is {rtt:?}");
    run.ok("heartbeat", json!({ "rtt_ms": rtt.as_secs_f64() * 1000.0 }));

    // The cut. First only the packets to the client drop: the server gets
    // the input and writes it, and its ack is lost. Then every packet drops.
    let (token, sid, held) = (c.resume_token().to_vec(), c.session_id().to_vec(), po.seq);
    relay.cut_down.store(true, Ordering::SeqCst);
    let seq = inp.send("typed in the cut").await?;
    want!(seq == 2, "the seq of the input in the cut is {seq}, want 2");
    tokio::time::sleep(Duration::from_millis(300)).await;
    relay.cut();
    wait_dead(run, &c).await?;
    want!(
        log.acked() == 1 && log.held().len() == 1,
        "the log holds {} input with ack {}, want 1 with ack 1",
        log.held().len(),
        log.acked()
    );
    drop(inp);
    drop(po);

    let relay2 = Relay::start(up).await.map_err(|e| Check(e.to_string()))?;
    let mut o = opts(a, &a.key)?;
    o.resume_token = token;
    o.panes = vec![("p1".into(), held)];
    let c2 = Client::connect(&via(&a.target, relay2.addr), o).await?;
    want!(
        c2.resumed() && c2.session_id() == sid,
        "resumed {}, session {}, want {}",
        c2.resumed(),
        hex(c2.session_id()),
        hex(&sid)
    );
    let mut po = c2.next_pane_output(WAIT).await?;
    want!(
        po.seq == held && !po.gap,
        "the resumed stream starts at {} gap {}, want {}",
        po.seq,
        po.gap,
        held
    );
    let mut inp = c2.open_input("p1", 0, log.clone()).await?;
    inp.wait_acked(2, WAIT).await?;
    let seq = inp.send("second").await?;
    want!(seq == 3, "the input seq after the resume is {seq}, want 3");
    inp.wait_acked(seq, WAIT).await?;
    let buf = po.expect("you typed: second\n", WAIT).await?;
    let text = String::from_utf8_lossy(&buf).into_owned();
    want!(
        count(&buf, b"you typed: typed in the cut\n") == 1,
        "the input of the cut is in the output {} times, want 1: {text:?}",
        count(&buf, b"you typed: typed in the cut\n")
    );
    want!(
        text.contains("after resume\n"),
        "the resumed output has no line from the server: {text:?}"
    );
    want!(
        !text.contains("hello from rust"),
        "the resumed output repeats bytes from before the offset: {text:?}"
    );
    run.ok(
        "resume after a cut",
        json!({ "session": hex(&sid), "from_seq": held, "output": text, "acked": log.acked() }),
    );

    // More input than the log holds, typed with no stream. The server must
    // write what the log kept, and take a key typed after that. A log that
    // drops its oldest input makes a hole in the seqs: the server then ends
    // each input stream with a protocol error.
    let full = InputLog::new();
    let typed = InputLog::MAX_HELD + 900;
    let mut refused = 0;
    for i in 0..typed {
        match full.add(format!("k{:05}", i + 1).as_bytes()) {
            Ok(_) => {}
            Err(Error::InputFull) => refused += 1,
            Err(e) => return Err(e.into()),
        }
    }
    let kept = full.held().len();
    want!(
        kept > 0 && kept < typed,
        "the log holds {kept} of {typed} inputs, so it has no limit to check"
    );
    let mut inp = c2.open_input("p2", 0, full.clone()).await?;
    if let Err(e) = inp.wait_acked(kept as u64, WAIT * 2).await {
        want!(
            false,
            "the server ended the input stream of a full log: {e} (acked {} of {kept})",
            full.acked()
        );
    }
    want!(refused == typed - kept, "the log refused {refused} inputs, want {}", typed - kept);
    let seq = inp.send("after the full log").await?;
    want!(
        seq == kept as u64 + 1,
        "the input seq after the full log is {seq}, want {}",
        kept + 1
    );
    inp.wait_acked(seq, WAIT).await?;
    run.ok(
        "input log full",
        json!({ "typed": typed, "kept": kept, "refused": refused, "acked": full.acked() }),
    );
    c2.close().await;

    refusals(run, a).await
}

async fn against_tuios(run: &mut Run, a: &Args) -> Result<(), Check> {
    let up = server_addr(&a.target).await;
    let relay = Relay::start(up).await.map_err(|e| Check(e.to_string()))?;
    let c = Client::connect(&via(&a.target, relay.addr), opts(a, &a.key)?).await?;
    run.note(
        "connected",
        json!({ "session": hex(c.session_id()), "principal": c.principal(), "target_session": c.session() }),
    );
    node_checks(run, a, &c)?;
    let sessions = c.call("list-sessions", None).await?;
    let names: Vec<String> = sessions["sessions"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(|s| s["name"].as_str().map(str::to_owned))
        .collect();
    want!(names.iter().any(|n| n == "work"), "list-sessions gave {names:?}");
    let windows = c.call("list-windows", Some(&json!({ "session": "work" }))).await?;
    let labels: Vec<String> = windows["windows"]
        .as_array()
        .into_iter()
        .flatten()
        .map(|w| {
            ["custom_name", "name", "title"]
                .iter()
                .find_map(|k| w[*k].as_str().filter(|s| !s.is_empty()))
                .unwrap_or("")
                .to_string()
        })
        .collect();
    want!(labels.iter().any(|l| l == "rs"), "list-windows has no window rs: {labels:?}");
    run.ok("sessions", json!({ "sessions": names, "windows": labels }));

    let mut ps = c.stream_pane("rs", StreamPaneOptions::default()).await?;
    run.note("stream-pane", json!({ "info": ps.info }));
    ps.write("echo trp-rust-$((6*7))\r").await?;
    let text = ps.expect("trp-rust-42", WAIT).await?;
    let tail = String::from_utf8_lossy(&text[text.len().saturating_sub(200)..]).into_owned();
    run.ok(
        "attach and type",
        json!({ "mode": ps.mode, "seq": ps.seq, "size": [ps.cols, ps.rows], "tail": tail }),
    );

    match c.call("list-windows", Some(&json!({ "session": "no-such-session" }))).await {
        Err(e @ Error::Verb { .. }) => {
            want!(e.code() == Some("session_not_found"), "the daemon error code is {:?}", e.code());
            run.ok("daemon error", json!({ "code": e.code(), "message": e.to_string() }));
        }
        other => return Err(Check(format!("a verb on a session that does not exist gave {other:?}"))),
    }

    let mut es = c
        .subscribe(Some(&json!({ "session": "work", "types": ["window-created"] })))
        .await?;
    let created = c
        .call("new-window", Some(&json!({ "session": "work", "name": "rs-events" })))
        .await?;
    let ev = es.next(Some(WAIT)).await?.ok_or_else(|| Check("the event stream ended".into()))?;
    want!(ev.r#type == "window-created", "the first event is {:?}", ev.r#type);
    let body: Value = serde_json::from_slice(&ev.json).unwrap_or(Value::Null);
    run.ok("events", json!({ "event": body, "new_window": created }));

    // The pane prints a line 3 seconds from now. The link is cut before
    // then, so the line comes out of the pane while no connection is up.
    ps.write("sleep 3; echo trp-cut-$((7*6))\r").await?;
    ps.expect("sleep 3; echo", WAIT).await?;
    let (token, sid) = (c.resume_token().to_vec(), c.session_id().to_vec());
    let resume = ps.resume_options();
    let from = ps.seq;
    want!(!token.is_empty(), "the server gave no resume token");
    relay.cut();
    wait_dead(run, &c).await?;
    drop(ps);

    let relay2 = Relay::start(up).await.map_err(|e| Check(e.to_string()))?;
    let mut o = opts(a, &a.key)?;
    o.resume_token = token;
    let c2 = Client::connect(&via(&a.target, relay2.addr), o).await?;
    want!(
        c2.resumed() && c2.session_id() == sid,
        "resumed {}, session {}, want {}",
        c2.resumed(),
        hex(c2.session_id()),
        hex(&sid)
    );
    let mut ps = c2.stream_pane("rs", resume).await?;
    want!(
        ps.mode == "resume" && ps.seq == from,
        "the stream after the cut is {} at {}, want resume at {from}",
        ps.mode,
        ps.seq
    );
    let text = ps.expect("trp-cut-42", WAIT).await?;
    let s = String::from_utf8_lossy(&text).into_owned();
    want!(
        !s.contains("trp-rust-42"),
        "the resumed stream repeats output from before the cut: {s:?}"
    );
    ps.write("echo trp-resumed-$((5*5))\r").await?;
    ps.expect("trp-resumed-25", WAIT).await?;
    run.ok(
        "resume after a cut",
        json!({ "session": hex(&sid), "from_seq": from, "mode": ps.mode, "output": s }),
    );
    ps.close();
    c2.close().await;

    refusals(run, a).await
}

fn hex(b: &[u8]) -> String {
    b.iter().map(|x| format!("{x:02x}")).collect()
}

#[tokio::main]
async fn main() {
    let a = parse_args();
    let mut run = Run {
        t0: Instant::now(),
        steps: Vec::new(),
    };
    let res = if a.mode == "reference" {
        reference(&mut run, &a).await
    } else {
        against_tuios(&mut run, &a).await
    };
    let failed = res.as_ref().err().map(|c| c.0.clone());
    let doc = json!({ "failed": failed, "steps": run.steps });
    std::fs::write(&a.out, serde_json::to_string_pretty(&doc).unwrap() + "\n").expect("write the transcript");
    match failed {
        Some(f) => {
            println!("FAIL: {f}");
            std::process::exit(1);
        }
        None => println!("transcript: {}", a.out),
    }
}
