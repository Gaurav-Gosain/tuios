//! Connect to a tuios server over TRP, list the panes of a session and read one.
//!
//! ```sh
//! tuios server --listen :7878          # on the server, prints the pin
//! cargo run --example list_and_read -- tuios://HOST:7878/SESSION --pin SHA256:...
//! ```
//!
//! The client proves the keys of ssh-agent and ~/.ssh/id_ed25519, id_ecdsa and
//! id_rsa, or the key that --key names. The server must hold the key in
//! authorized_keys.

use std::io::Write;
use std::time::{Duration, Instant};

use serde_json::{json, Value};
use tuios_trp::{load_key, Client, ConnectOptions, PaneFrame, StreamPaneOptions};

/// Removes the CSI, OSC and other escape sequences of VT output.
fn plain(b: &[u8]) -> String {
    let s = String::from_utf8_lossy(b);
    let mut out = String::new();
    let mut it = s.chars().peekable();
    while let Some(c) = it.next() {
        if c != '\x1b' {
            out.push(c);
            continue;
        }
        match it.next() {
            Some('[') => {
                for c in it.by_ref() {
                    if ('@'..='~').contains(&c) {
                        break;
                    }
                }
            }
            Some(']') => {
                while let Some(c) = it.next() {
                    if c == '\x07' || (c == '\x1b' && it.peek() == Some(&'\\')) {
                        if c == '\x1b' {
                            it.next();
                        }
                        break;
                    }
                }
            }
            _ => {}
        }
    }
    out
}

fn usage() -> ! {
    eprintln!(
        "usage: list_and_read tuios://HOST[:PORT]/SESSION --pin SHA256:... [--key FILE] [--window NAME] [--type TEXT] [--follow SECONDS]"
    );
    std::process::exit(2)
}

#[tokio::main]
async fn main() -> tuios_trp::Result<()> {
    let mut args = std::env::args().skip(1);
    let (mut target, mut pin, mut key, mut window, mut text, mut follow) = (None, None, None, None, None, 0.0f64);
    while let Some(a) = args.next() {
        match a.as_str() {
            "--pin" => pin = args.next(),
            "--key" => key = args.next(),
            "--window" => window = args.next(),
            "--type" => text = args.next(),
            "--follow" => follow = args.next().and_then(|s| s.parse().ok()).unwrap_or_else(|| usage()),
            _ if target.is_none() && !a.starts_with("--") => target = Some(a),
            _ => usage(),
        }
    }
    let (Some(target), Some(pin)) = (target, pin) else { usage() };
    let mut opts = ConnectOptions::new(pin.parse()?);
    if let Some(k) = key {
        opts = opts.signers(vec![load_key(k)?]);
    }
    let c = Client::connect(&target, opts).await?;
    println!("connected: session {}, key {}", hex(c.session_id()), c.principal());
    let params = if c.session().is_empty() {
        json!({})
    } else {
        json!({ "session": c.session() })
    };
    let list = c.call("list-windows", Some(&params)).await?;
    let windows = list.get("windows").and_then(Value::as_array).cloned().unwrap_or_default();
    println!("{} panes:", windows.len());
    let field = |w: &Value, k: &str| w.get(k).and_then(Value::as_str).unwrap_or_default().to_string();
    for w in &windows {
        let name = [field(w, "custom_name"), field(w, "name")]
            .into_iter()
            .find(|s| !s.is_empty())
            .unwrap_or_else(|| "-".into());
        let id = field(w, "id");
        println!("  {:8}  {:<16} {}", &id[..id.len().min(8)], name, field(w, "title"));
    }
    if windows.is_empty() {
        c.close().await;
        return Ok(());
    }
    let window = window.unwrap_or_else(|| field(&windows[0], "id"));
    let short = &window[..window.len().min(8)];

    let mut cp = params.clone();
    cp["window"] = Value::from(window.as_str());
    cp["trim"] = Value::from(true);
    let cap = c.call("capture-pane", Some(&cp)).await?;
    println!("--- capture-pane {short} ---");
    println!(
        "{}",
        cap.get("content")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .trim_end_matches('\n')
    );

    let mut ps = c.stream_pane(&window, StreamPaneOptions::default()).await?;
    println!(
        "--- stream-pane {short}: {} at seq {}, {}x{} ---",
        ps.mode, ps.seq, ps.cols, ps.rows
    );
    if let Some(t) = &text {
        ps.write(format!("{t}\r")).await?;
    }
    let wait = follow.max(if text.is_some() { 2.0 } else { 0.5 });
    let end = Instant::now() + Duration::from_secs_f64(wait);
    let mut out = std::io::stdout();
    loop {
        let left = end.saturating_duration_since(Instant::now());
        if left.is_zero() {
            break;
        }
        match ps.next(Some(left)).await {
            Ok(Some(PaneFrame::Snapshot { data, .. })) | Ok(Some(PaneFrame::Output { data, .. })) => {
                let _ = out.write_all(plain(&data).as_bytes());
                let _ = out.flush();
            }
            Ok(Some(PaneFrame::Exit { reason })) => {
                println!("\n[the pane stream ended: {reason}]");
                break;
            }
            Ok(Some(_)) => {}
            Ok(None) | Err(tuios_trp::Error::Timeout(_)) => break,
            Err(e) => return Err(e),
        }
    }
    println!();
    ps.close();
    c.close().await;
    Ok(())
}

fn hex(b: &[u8]) -> String {
    b.iter().map(|x| format!("{x:02x}")).collect()
}
