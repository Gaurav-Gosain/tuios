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

**The node id.** The node id of a server is its public key, in 52
characters of base32. `tuios server --listen` prints it. When the client
connects, the server sends its node id. The client checks that the node id
gives the pin that it checked. Then it keeps the node id and the address in
`known_nodes` in the state folder of tuios. Later, `tuios://NODE/SESSION`
connects to the last address of the node, with the pin of the node:

```bash
tuios connect tuios://NODE/work
```

A node id URI has no port. The client refuses a node id that it does not
keep, so a link with a node id reaches only a server that you reached
before. `tuios connect --forget tuios://NODE` drops the node and the pin of
its address.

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

**Resume.** After a lost connection, the client sends a resume token. The
token works only with the key that got it, and only after the client proves
that key again.

## Relays

A relay passes TRP packets between a client and a server that the client
cannot reach directly, for example a server behind a NAT. Relays are
experimental. QUIC runs through the relay, so the pin check, the SSH key
proof and the resume are the same as on a direct connection. Direct paths
through a NAT (hole punching) come later.

The tuios project runs no relay. Run your own relay on a machine with a
public address:

```bash
tuios relay --listen :443 --url https://relay.example.net/tuios/relay --allow-nodes ~/relay-nodes
```

- **Who can home.** A server homes on the relay with its node id. Only the
  node ids in the `--allow-nodes` file can home. Put one node id on each
  line. `tuios server --listen` prints the node id of a server. The relay
  reads the file again when it changes.
- **Who can send.** A client sends to a homed server only with a ticket that
  the server signed for the key of the client. A ticket is not access to the
  server. The client still checks the pin and proves an SSH key.
- **The relay key.** Without `--cert` and `--key`, the relay makes a TLS
  key in the state folder of tuios and prints its pin. A client checks the
  relay key with that pin.
- **What the relay sees.** The relay cannot read or change the packets. It
  sees node ids, addresses, packet sizes and times. Its worst attack is to
  drop packets.
- **Limits.** Each connection can send 2 MB/s, with a burst of 4 MB. One
  address can open 32 connections. A connection that sends no valid proof in
  10 seconds is closed.

When the relay stops, it tells each peer to connect again, and writes its
counters to the log. The protocol is in
[protocol/TRP-RELAY.md](protocol/TRP-RELAY.md).

**Home a server on a relay.** Put the relay in `[trp.reach]` of the
config of the server, with the pin that `tuios relay` prints:

```toml
[trp.reach]
relays = [{ url = "https://relay.example.net/tuios/relay", pin = "SHA256:..." }]
```

`tuios server --listen` then keeps a connection to each relay, at most 3,
and connects again after a loss. Add the node id of the server to the
`--allow-nodes` file of the relay.

**Connect through a relay.** Put the same relay in `[trp.reach]` of the
config of the client. Connect to the server once by its address, for
example on the same network. The Welcome of the server gives the relays and
a ticket for the relay key of the client. The client keeps the relays in
`known_nodes` and the ticket in `relay_tickets`, in the state folder of
tuios. After that, `tuios connect tuios://NODE/SESSION` reaches the server
from any network:

```bash
tuios connect tuios://NODE/work
```

The client tries the last address of the node and the relays at the same
time. The first path that connects wins. The screen shows the path, such as
"Connected over quic through the relay relay.example.net:443, 40 ms". The
relay key of the client is `reach_key` in the state folder. It is not your
SSH key, and it gives access to nothing but the relay.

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
