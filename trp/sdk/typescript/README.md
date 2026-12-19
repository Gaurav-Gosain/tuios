# tuios-trp: the TypeScript SDK of TRP

Status: experimental. Version 0.1.0. It speaks version 1 of the tuios remote
protocol (TRP), which can change without notice.

TRP connects a program to a tuios server across a network. The protocol is in
[docs/protocol/TRP.md](../../../docs/protocol/TRP.md). This SDK gives a
TypeScript or JavaScript program the same access as the local socket of
tuios: the JSON verbs, the events, and the output and input of panes. It has
the same shape as the [Python SDK](../python).

## What it does

- The codec for every message of `trp/proto/tuios.proto`. It passes all the
  checks of the conformance suite.
- In Node: the TCP carrier of section 2.3 (TLS 1.3, ALPN `tuios/1`, the
  stream multiplexer). The client checks the key of the server against a pin.
  Node has no QUIC, so the SDK does not use QUIC.
- Authentication with an SSH key, from ssh-agent or from a key file
  (ed25519, ECDSA or RSA, without a passphrase).
- Verbs, events, and pane output and input. The heartbeat, `ping`, and a
  resume with the resume token are included.
- The session code runs on any carrier that implements `Conn` in
  `src/carrier.ts`, so the same client runs in a browser.

The SDK does not do QUIC, screen state (section 7.3) or 0-RTT data.

## Requirements

Node 24 or later. Node runs the `.ts` files directly, so there is no build
step and no runtime dependency. `npm ci` installs only the type checker.

## Connect

On the server, start the TRP server. It prints the pin of its key.

```sh
tuios server --listen :7878
```

Add the public key of the client to `~/.ssh/authorized_keys` on the server.
Then connect:

```ts
import { connect } from "./src/node.ts";

const c = await connect("tuios://buildbox:7878/work", { pin: "SHA256:..." });
console.log(await c.call("list-windows", { session: "work" }));
c.close();
```

`connect` tries the keys of ssh-agent, then `~/.ssh/id_ed25519`, `id_ecdsa`
and `id_rsa` without a passphrase. Give `signers: [loadKey(path)]` to use one
key.

## Verbs

`call(name, params)` sends one JSON verb and returns its result. The verbs and
their params are in [docs/protocol-verbs.md](../../../docs/protocol-verbs.md).
A verb that fails throws `VerbError`. `VerbError.code` is the error code of
the daemon, such as `session_not_found`.

## Events

```ts
const events = await c.subscribe({ session: "work", types: ["window-created"] });
for await (const ev of events) console.log(ev.type, new TextDecoder().decode(ev.json));
```

## Read and type into a pane

`streamPane` runs the `stream-pane` verb on a TRP daemon stream. It gives the
output of one pane and takes input for it.

```ts
const ps = await c.streamPane("build");
await ps.write("make test\r");
await ps.expect("PASS", 60_000);
for await (const f of ps) {
  // f.kind is snapshot, output, resize, error, history or exit.
}
```

`nextPaneOutput` and `openInput` use the pane-output and input streams of TRP
(sections 7.1 and 7.4). tuios opens those streams only inside the attach of
a full tuios client. Use `streamPane` for a pane of tuios.

## Resume

Keep `c.resumeToken`, the offset of each pane-output stream (`po.seq`) and
the `InputLog` of each input stream. After a cut, connect again:

```ts
const c2 = await connect(target, { pin, resumeToken: c.resumeToken, panes: [["p1", po.seq]] });
const po2 = await c2.nextPaneOutput();       // starts at the offset held
const in2 = await c2.openInput("p1", { log }); // sends again what was not acknowledged
```

Check `c2.resumed`. When it is false, the server no longer holds the session,
for example after a restart. The seqs of an input log count in one session, so
`openInput` numbers the held inputs again from 1. To drop the held inputs,
give `openInput` a new `InputLog`.

Call `close()` on a pane-output stream that you stop reading. Its unread
bytes hold back the window of the connection.

## Example

`examples/list-and-read.ts` connects, lists the panes of a session, and reads
one pane:

```sh
node examples/list-and-read.ts tuios://buildbox:7878/work --pin SHA256:... --window build
```

## Tests

```sh
npm ci
npm run check        # the type checker
npm test             # the vectors and the key proofs, in Node
npm run gen:check    # src/messages.ts matches the schema
```

Run the conformance suite from the `trp` folder:

```sh
go run ./cmd/trpconform -- node sdk/typescript/src/conform.ts
```

`TestTRPTypeScriptSDKConformance`, `TestTRPTypeScriptSDKAgainstTheGoSession`
and `TestTRPTypeScriptSDKAgainstTuios` in `e2e/tui/trp_typescript_test.go`
run the suite, `test/e2e.ts` and the example against the Go session layer
and against `tuios server --listen`. They use `TUIOS_TRP_NODE`, or `node` on
the PATH.

## Messages

`src/messages.ts` is made from the schema. After a change to
`trp/proto/tuios.proto`, run:

```sh
npm run gen
```
