# tuios-trp: the Python SDK of TRP

Status: experimental. Version 0.1.0. It speaks version 1 of the tuios remote
protocol (TRP), which can change without notice.

TRP connects a program to a tuios server across a network. The protocol is in
[docs/protocol/TRP.md](../../../docs/protocol/TRP.md). This SDK gives a Python
program the same access as the local socket of tuios: the JSON verbs, the
events, and the output and input of panes.

## What it does

- The codec for every message of `trp/proto/tuios.proto`. It passes all the
  checks of the conformance suite.
- QUIC with ALPN `tuios/1`. The client checks the key of the server against a
  pin.
- Authentication with an SSH key, from ssh-agent or from a key file.
- Verbs, events, and pane output and input. The heartbeat, `ping`, and a
  resume with the resume token are included.

The SDK does not do the TCP fallback (section 2.3), screen state (section
7.3), or 0-RTT data. A server that refuses QUIC cannot take this client.

## Install

The SDK needs Python 3.11 or later, `aioquic` and `cryptography`.

```sh
cd trp/sdk/python
python3 -m venv .venv
.venv/bin/pip install -e .
```

`requirements.txt` pins the dependencies with hashes, for CI.

## Connect

On the server, start the TRP server. It prints the pin of its key.

```sh
tuios server --listen :7878
```

Add the public key of the client to `~/.ssh/authorized_keys` on the server.
Then connect:

```python
import asyncio
from tuios_trp import Client

async def main():
    async with await Client.connect("tuios://buildbox:7878/work", pin="SHA256:...") as c:
        print(await c.call("list-windows", {"session": "work"}))

asyncio.run(main())
```

`Client.connect` tries the keys of ssh-agent, then `~/.ssh/id_ed25519`,
`id_ecdsa` and `id_rsa` without a passphrase. Give `signers=[load_key(path)]`
to use one key.

## Verbs

`call(name, params)` sends one JSON verb and returns its result. The verbs and
their params are in [docs/protocol-verbs.md](../../../docs/protocol-verbs.md).
A verb that fails raises `VerbError`. `VerbError.code` is the error code of
the daemon, such as `session_not_found`.

## Events

```python
events = await c.subscribe({"session": "work", "types": ["window-created"]})
async for ev in events:
    print(ev.type, ev.json)
```

## Read and type into a pane

`stream_pane` runs the `stream-pane` verb on a TRP daemon stream. It gives
the output of one pane and takes input for it.

```python
ps = await c.stream_pane("build")
ps.write("make test\r")
await ps.expect("PASS", timeout=60)
async for frame in ps:
    ...  # Snapshot, Output, Resize, StreamError, History or Exit
```

`next_pane_output` and `open_input` use the pane-output and input streams of
TRP (sections 7.1 and 7.4). tuios opens those streams only inside the attach of
a full tuios client. Use `stream_pane` for a pane of tuios.

## Example

`examples/list_and_read.py` connects, lists the panes of a session, and reads
one pane:

```sh
python examples/list_and_read.py tuios://buildbox:7878/work --pin SHA256:... --window build
```

## Tests

Run the conformance suite from the `trp` folder:

```sh
PYTHONPATH=sdk/python go run ./cmd/trpconform -- sdk/python/.venv/bin/python -m tuios_trp.conform
```

`TestTRPPythonSDKAgainstTheGoSession` and `TestTRPPythonSDKAgainstTuios` in
`e2e/tui/trp_python_test.go` drive `tests/e2e.py` and the example against the
Go session layer and against `tuios server --listen`. They use
`TUIOS_TRP_PYTHON`, or `.venv` in this folder.

## Messages

`tuios_trp/messages.py` is made from the schema. After a change to
`trp/proto/tuios.proto`, run:

```sh
python tools/gen_messages.py ../../proto/tuios.proto tuios_trp/messages.py
```
