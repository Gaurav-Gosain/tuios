# TRP: the tuios remote protocol

> **Experimental.** TRP is new and off by default. Its wire format and its
> commands can change in a release. The host links of tuios stay on SSH,
> except for a host whose address you set to `tuios://` (see "A host over
> TRP").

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
read and write every file that the user can read and write. Give TRP access
only to keys that you would give an SSH login.

**Host links.** A client with an accepted key can also open a host link
(see "A host over TRP"). The link reaches the daemon through its link
sockets, so it gets what the `[hosts]` policy of the server gives the machine
that the link names, as a link over SSH does. The name comes from the client,
as for `tuios stdio-proxy` without `--as`. The policy is a boundary only
when it gives each name no more than you would give any accepted key.

**Resume.** After a lost connection, the client sends a resume token. The
token works only with the key that got it, and only after the client proves
that key again.

## A host over TRP

A host in the `[hosts]` table can use TRP for its link in place of SSH. Set
its address to the URI of its TRP server:

```toml
[hosts.build]
addr = "tuios://buildbox:7878"
```

This is experimental and only for the hosts that you set this way. Every
other host stays on SSH. Keep the pin of the server first, one time:

```bash
tuios connect --pin SHA256:... tuios://buildbox:7878 --call list-sessions
```

`tuios server pin` on the server prints the pin. Without a kept pin, the
link does not start, and `tuios hosts` says so.

The daemon then opens the link over TRP. The link carries the same streams as
a link over SSH, so the rail, `tuios cp` with folders, `--conflict` and the
transfer list work as they do over SSH. On the server, the link reaches the
daemon through its link sockets, so its `[hosts]` policy and its
`files_roots` apply as for a link over SSH.

`tuios hosts` marks the address with "(TRP, experimental)", and the host
page in Settings says that the link runs over TRP. Commands that run ssh to
the host, such as `tuios hosts setup`, `tuios hosts sync` and
`tuios new --host NAME --ssh`, refuse a TRP host.

## Apps

An app reaches the daemon over TRP through `internal/trpclient`. Its
`Client` is a `daemonclient.Transport`. Each `Open` opens a daemon stream: a
new connection to the daemon's socket on the server. The app lists, follows
events, streams panes and answers for the person as on the local socket.

## Limits

- The host links of tuios use SSH, except for a host with a `tuios://`
  address.
- A client attaches to one machine. The client does not see the hosts of
  that machine.
- While a client is cut off and its session is held, a `send-keys` on the
  server can wait for that client.
- The server ends a session that has no connection for 10 minutes.
