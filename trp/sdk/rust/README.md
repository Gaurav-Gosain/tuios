# tuios-trp: the Rust SDK of TRP

Status: experimental. Version 0.1.0. It speaks version 1 of the tuios remote
protocol (TRP), which can change without notice.

TRP connects a program to a tuios server across a network. The protocol is in
[docs/protocol/TRP.md](../../../docs/protocol/TRP.md). This SDK gives a Rust
program the same access as the local socket of tuios: the JSON verbs, the
events, and the output and input of panes.

## What it does

- The codec for every message of `trp/proto/tuios.proto`. It passes all the
  checks of the conformance suite.
- QUIC with ALPN `tuios/1`, on quinn and rustls. The client checks the key of
  the server against a pin.
- Authentication with an SSH key, from ssh-agent or from a key file.
- Verbs, events, and pane output and input. The heartbeat, `ping`, and a
  resume with the resume token are included.

The SDK does not do the TCP fallback (section 2.3), screen state (section
7.3), or 0-RTT data. A server that refuses QUIC cannot take this client.

## Install

The SDK needs a stable Rust (it is tested with 1.91) and the tokio runtime. It is not on
crates.io. Use it from this folder:

```toml
[dependencies]
tuios-trp = { path = "path/to/tuios/trp/sdk/rust" }
tokio = { version = "1", features = ["macros", "rt-multi-thread"] }
```

## Connect

On the server, start the TRP server. It prints the pin of its key.

```sh
tuios server --listen :7878
```

Add the public key of the client to `~/.ssh/authorized_keys` on the server.
Then connect:

```rust
use tuios_trp::{Client, ConnectOptions};

#[tokio::main]
async fn main() -> tuios_trp::Result<()> {
    let pin = "SHA256:...".parse()?;
    let c = Client::connect("tuios://buildbox:7878/work", ConnectOptions::new(pin)).await?;
    let windows = c.call("list-windows", Some(&serde_json::json!({ "session": "work" }))).await?;
    println!("{windows}");
    c.close().await;
    Ok(())
}
```

`Client::connect` tries the keys of ssh-agent, then `~/.ssh/id_ed25519`,
`id_ecdsa` and `id_rsa` without a passphrase. Give
`ConnectOptions::new(pin).signers(vec![load_key(path)?])` to use one key.

## Verbs

`call(name, params)` sends one JSON verb and returns its result. The verbs and
their params are in [docs/protocol-verbs.md](../../../docs/protocol-verbs.md).
A verb that fails returns `Error::Verb`. `Error::code` gives the error code
of the daemon, such as `session_not_found`.

## Events

```rust
let mut events = c.subscribe(Some(&json!({ "session": "work", "types": ["window-created"] }))).await?;
while let Some(ev) = events.next(None).await? {
    println!("{} {}", ev.r#type, String::from_utf8_lossy(&ev.json));
}
```

## Read and type into a pane

`stream_pane` runs the `stream-pane` verb on a TRP daemon stream. It gives
the output of one pane and takes input for it.

```rust
let mut ps = c.stream_pane("build", StreamPaneOptions::default()).await?;
ps.write("make test\r").await?;
ps.expect("PASS", Duration::from_secs(60)).await?;
while let Some(frame) = ps.next(None).await? {
    // Snapshot, Output, Resize, Error, History, Exit or Unknown
}
```

`next_pane_output` and `open_input` use the pane-output and input streams of
TRP (sections 7.1 and 7.4). tuios opens those streams only inside the attach of
a full tuios client. Use `stream_pane` for a pane of tuios.

## Resume

When the link breaks, the heartbeat finds it dead after two intervals with no
frame from the server, and `wait_closed` returns. Connect again with the
resume token of the old client, and open the pane stream from where the old
one stopped:

```rust
let opts = ConnectOptions::new(pin).resume(&old, vec![]);
let c = Client::connect(target, opts).await?;
assert!(c.resumed());
let mut ps = c.stream_pane("build", old_stream.resume_options()).await?;
// ps.mode is "resume": the first bytes are the ones after old_stream.seq.
```

For the pane-output streams of TRP, give the pane offsets in `resume`, and
open the input stream again with the same `InputLog`: the input that has no
ack goes first, and the server drops what it already wrote. When
`c.resumed()` is false, the server no longer holds the session, for example
after a restart. The seqs of an input log count in one session, so
`open_input` numbers the held input again from 1. To drop the held input,
give `open_input` a new `InputLog`.

## Example

`examples/list_and_read.rs` connects, lists the panes of a session, and reads
one pane:

```sh
cargo run --example list_and_read -- tuios://buildbox:7878/work --pin SHA256:... --window build
```

## Tests

`just trp-rust` runs all of them: `cargo test`, the conformance suite and the
e2e tests.

- `cargo test` checks that `src/messages.rs` matches the schema, and runs
  every vector of `trp/testdata/vectors` in the process.
- The conformance suite, from the `trp` folder:

  ```sh
  go run ./cmd/trpconform -- sdk/rust/target/debug/trp-conform
  ```

- `TestTRPRustSDKAgainstTheGoSession` and `TestTRPRustSDKAgainstTuios` in
  `e2e/tui/trp_rust_test.go` drive `examples/e2e.rs` and the example against
  the Go session layer and against `tuios server --listen`. Both cut the link
  with a UDP relay and resume the session. They run with
  `TUIOS_TRP_RUST=1`, and use `TUIOS_TRP_CARGO_TARGET` as the cargo target
  dir.

## Messages

`src/messages.rs` is made from the schema by `tools/gen_messages.rs`. After a
change to `trp/proto/tuios.proto`, run:

```sh
TRP_REGEN=1 cargo test --test generated
```
