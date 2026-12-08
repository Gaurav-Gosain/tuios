# TRP: the tuios remote protocol

> **Experimental.** TRP is new and off by default. Its wire format and its
> commands can change in a release. The host links of tuios stay on SSH.

TRP lets a tuios client on one machine use the daemon of another machine.
It runs over QUIC on UDP. When UDP is blocked, it runs over TLS on TCP on the
same port. A TRP client:

- attaches a full tuios client to a session on the other machine,
- sends every verb of the [protocol](protocol.md) and gets its result,
- copies files with `tuios cp`,
- connects again after a lost connection, and gets the pane output that came
  while the connection was down.

The wire format is in the [TRP specification](protocol/TRP.md).

## Turn it on

TRP does nothing until you start a server. Start the server on the machine
that has the sessions:

```bash
tuios server --listen :7878
```

The server runs until you stop it. It starts the daemon when none runs. Run
it outside a tuios pane, for example as a user service. The daemon treats the
calls of a process in a pane as calls from that pane.

`tuios server` with no `--listen` does not start. Open UDP and TCP port 7878
in the firewall if a client connects from another network.

On the client, connect one time over the SSH host link to get the pin of the
server. The host must be in the `[hosts]` table (see
[CONFIGURATION.md](CONFIGURATION.md)):

```bash
tuios connect build
```

The client asks the daemon of `build` for the pin over SSH, keeps the pin,
and attaches. After that, connect straight over TRP:

```bash
tuios connect tuios://buildbox/work
```

The URI is `tuios://HOST[:PORT]/SESSION`. The port is 7878 when the URI names
none. Without a session, the client attaches the most recent session. A
session that does not exist is made.

When the `[hosts]` address of the host is an ssh_config alias, give the
address of the TRP server with `--addr HOST[:PORT]`.

To copy files, put a `tuios://` URI on one side of `tuios cp`:

```bash
tuios cp ./build.tar tuios://buildbox/build.tar
tuios cp tuios://buildbox/logs/app.log ./
```

A relative path on the server is under the home folder of the user.

To send one verb and print its result:

```bash
tuios connect tuios://buildbox --call list-sessions
```

To reach a TCP port on the loopback of the server, as `ssh -L` does:

```bash
tuios connect tuios://buildbox --forward 8080
```

The client listens on 127.0.0.1 here, on the same port when it is free, and
prints the address. `--local PORT` picks the port here, and `--local 0`
takes any free port. Each connection to that address goes over TRP to the
port on the server, until you stop the client with Ctrl+C. The server opens
only ports on its own loopback, and at most 64 forwarded connections for each
session.

## Security model

The server and the client each prove a key.

**The server key.** The server makes an Ed25519 key the first time it runs,
and keeps it in the state folder of tuios, with mode 0600. The pin of the
server is `SHA256:` and the base64 of the hash of its public key. The pin is
not a secret. `tuios server pin` prints it.

**The pin.** The client checks the server key against the pin on every
connection. When the key does not match, the client stops and sends nothing.
The client gets the first pin in one of two ways:

- `tuios connect HOST` asks the daemon of the host for the pin over the SSH
  host link. This is as safe as your SSH host key check.
- `--pin SHA256:...` gives the pin by hand. Get it with `tuios server pin` on
  the server. The client keeps the pin only after a connection succeeds.

The client keeps the pins in `known_pins` in the state folder of tuios. When
the key of a server changes, the client refuses to connect. Check the new key
with `tuios server pin` on the server, then run
`tuios connect --forget HOST[:PORT]` and connect again.

**The client key.** The client proves an SSH key of the user. It uses the
keys in ssh-agent, then `~/.ssh/id_ed25519`, `~/.ssh/id_ecdsa` and
`~/.ssh/id_rsa`. A key with a passphrase works only through ssh-agent. The
signature covers a value from the TLS session (the TLS exporter), so an
attacker cannot use it on a different connection.

**Which keys the server accepts.** The server accepts the keys in
`~/.ssh/authorized_keys` of the user that runs it, or in the file that
`--authorized-keys` names. It reads the file again when the file changes. It
does not accept these lines:

- a line with an option other than `no-agent-forwarding`,
  `no-x11-forwarding` or `no-user-rc`. Thus a key with `command=` or
  `from=` cannot connect over TRP.
- an SSH certificate.

**What a client can do.** The server runs no verb before the client proves
its key. After that, the client can do what the user can do in a tuios
client on the server: read and type into every pane, run every verb, and
read and write every file that the user can read and write, and reach every
TCP port on the loopback of the server with `--forward`. Give TRP access only
to keys that you would give an SSH login. A key with `no-port-forwarding`
cannot connect over TRP at all, because the server does not accept that
option.

**Resume.** After a lost connection, the client sends a resume token. The
token works only with the key that got it, and only after the client proves
that key again.

## Apps

An app reaches the daemon over TRP through `internal/trpclient`. Its
`Client` is a `daemonclient.Transport`. Each `Open` opens a daemon stream: a
new connection to the daemon's socket on the server. The app lists, follows
events, streams panes and answers for the person as on the local socket.

## Limits

- The host links, the rail and the host menus of tuios still use SSH.
- A client attaches to one machine. The client does not see the hosts of
  that machine.
- While a client is cut off and its session is held, a `send-keys` on the
  server can wait for that client.
- The server ends a session that has no connection for 10 minutes.
