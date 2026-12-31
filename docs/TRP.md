# TRP: the tuios remote protocol

> **Experimental.** TRP is new and off by default. Its wire format and its
> commands can change in a release. Host links use SSH by default.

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

On the client, add the host to [the hosts table](CONFIGURATION.md#the-hosts-table).
This example uses the name `build` for a machine at `buildbox`.

```toml
[hosts.build]
addr = "buildbox"
```

If the daemon on the client machine is running, run `tuios config apply`
in a terminal outside tuios.
Connect once over the SSH host link to get the server pin.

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

One slash after the host starts in the remote user's home folder.
Two slashes start at the root. For example, `tuios://buildbox//var/log/app.log` names `/var/log/app.log`.

A copy over TRP never replaces a different file. It gets a new name, such as `build (2).tar`, and `tuios cp` prints that name.
`--conflict` accepts only `keep-both` here.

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

## Lost connections

When the connection drops, the server keeps the session. The client connects
again and resumes it, also after a laptop sleeps for a night. The server
keeps a session with no connection for 24 hours by default. To change the
time, start the server with `--hold`:

```bash
tuios server --listen :7878 --hold 168h
```

Or set `trp_hold_minutes` in the `[daemon]` table of the config. A hold of 0
keeps the session until the server stops. A held session uses no CPU while
it waits. Its memory is the pane output that the server keeps for the
resume, at most `trp_attach_memory_mb` for each key.

While a client is cut off, the server tells the daemon that the client is
away. A `send-keys` or another verb on the server then acts on the session
and does not wait for the client. When the client resumes, it shows the
current screen.

## Security model

The server and the client each prove a key.

**The server key.** The server makes an Ed25519 key the first time it runs,
and keeps it in the state folder of tuios, with mode 0600. The pin of the
server is `SHA256:` and the base64 of the hash of its public key. The pin is
not a secret. Run `tuios server pin` on the server while it is running.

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
  `no-x11-forwarding` or `no-user-rc`, except a link-only line. Thus a key
  with `from=` or another `command=` cannot connect over TRP.
- a line with `restrict`, `no-pty` or `no-port-forwarding` and no
  `command=`.
- an SSH certificate.

A link-only line has `command="tuios stdio-proxy --as NAME"`, and it can
also have `restrict`, `no-pty` and `no-port-forwarding`. A key on a
link-only line can open host link streams and nothing more. When
the line of a key changes or goes away, the server ends each session of that
key. The client then connects again with what the new line allows.

**A flood of connections.** Anyone who can reach the port can open connections
that prove no key. The server holds places for them:

- Half of the places are only for known addresses. An address is known for 30
  days after a client there proved a key. It is one IPv4 address, or one IPv6
  /64. The server knows at most 256 of them and forgets the oldest one first.
  The list is in the file `known_addresses` beside the server key, with mode
  0600. It does not sign anyone in.
- Any client can use the other half. A resume token can move a connection
  to the first half. Each session can get up to two places this way.
- A client has 4 seconds in its place to prove its key. With no flood, it has 30
  seconds.
- By default, each half allows 8 places per IPv4 address.
  For IPv6, the first half counts each `/64`. The other half counts each `/56`.
- Anyone can write a false address on a QUIC packet. A connection therefore holds
  no place until it proves its address. A TCP connection has proved it. A QUIC
  connection proves it when its handshake ends, or with one more round trip.
- The server asks a QUIC client for that round trip in two cases only. Another
  connection from the same address has not proved it yet, or half of all places
  are taken. Connections without a proof count for that half.
- When all places of a half are taken, the network with the most places gives one
  up, and in it the address with the most. It gives up the oldest one that is
  past its 4 seconds. A network is a /16, or a /48 for IPv6.
- A client from a network or an address that has fewer places does not wait for
  those 4 seconds. It gets the newest place of the crowd.
- When the crowd has nothing to give, the client gets the oldest place that is
  past its 4 seconds.
- An address that closes connections without a key counts as a larger crowd for
  the next 30 seconds.
- Else the server refuses the client. A refused client loses nothing. The tuios
  client tries again for 20 seconds.
- After 8 wrong keys, an address must wait before the next one. The wait grows
  to 30 seconds. A known address waits only for its own wrong keys.

The places can cost 100 MB of memory while a flood goes on, and connections
without a proof 50 MB more. A machine with less
than 4 GB has fewer places, and at least 512.

A flood from other addresses does not keep out a client at a known address. This
has limits:

- A client at a new address can have to wait while a flood goes on. It gets in at
  once while the flood comes from fewer networks than half of the places.
- An attacker in the same /16 or the same /48 as a client at a new address can
  keep that client out for longer than 20 seconds. Try again, or sign in from a
  place that you used before.
- Someone behind the same address as you shares its places and its wrong keys.
- When you need more than 4 seconds for a passphrase or a hardware key during a
  flood, the server can close the connection. Then connect again.

A client from before this change does not try again when you connect. It shows
`CONNECTION_REFUSED` or says that the server may be busy. A client that lost its
connection does try again.

**What a client can do.** The server runs no verb before the client proves
its key. After that, the client can do what the user can do in a tuios
client on the server: read and type into every pane, run every verb, and
read and write every file that the user can read and write, and reach every
TCP port on the loopback of the server with `--forward`. Give TRP access only
to keys that you would give an SSH login. A key on a line with
`no-port-forwarding` either cannot connect over TRP, or connects as a
link-only key, which opens no forward.

**Agent tokens.** An agent or a script on another machine can use an
agent token in place of an SSH key. A token gets only what it names, until it
expires or you revoke it:

```sh
# Read session work and type into its pane build, for 8 hours
tuios server token create --label ci --grants read,write --session work --pane build --expires 8h

# Reach only port 8080 of this machine with tuios connect --forward
tuios server token create --label preview --stream forward --port 8080

tuios server token list
tuios server token revoke ID
```

The settings do the same in Daemon, Agent tokens: make a token on a form,
copy it once, and open a token to revoke it.

A token names pane grants (`read`, `write`, `mail`, `fan`, `respond`,
`files`, `task`, `admin`, as `tuios pane-grants` describes them) and TRP
streams (`attach`, `transfer`, `forward`). `attach` needs `admin`.
A transfer token can read and write only in the folders you select.
It cannot replace a file. It cannot reach keys, credentials, shell start files or tuios settings.
The default for new and older tokens is `~/Downloads/tuios`.
Choose **Which folders?** in the token settings, or use the commands below.

```bash
tuios server token create --stream transfer --files-roots '~/project'
tuios server token list
tuios server token folders ID --files-roots '~/project,~/Downloads'
```

A token with `admin` cannot bind to a session. `--port` limits `forward` to some ports, at most 16.
Without `--port`, `forward` reaches every port of the loopback, as an SSH
key does, so it needs `admin` too. Every other grant reaches the session of its holder, as
for a pane, so it needs `--session`. A token that names nothing grants nothing, so tuios
refuses to make it. The token is shown once. tuios keeps only its SHA-256, in
`tokens.json` in the state folder, with mode 0600. Only you, or a pane that
holds `admin` and every grant of the token, can make or revoke one, and
never over a host link. The expiry is 1 hour by default, at most 30 days.

On the other machine, give the token in place of a key, in the environment
or in a file. The client then loads no SSH key:

```sh
TUIOS_TRP_TOKEN=tt1_... tuios connect --pin SHA256:... tuios://buildbox --call capture-pane --params '{"session":"work"}'
tuios connect --token-file ~/.config/ci/tuios-token tuios://buildbox/work
```

The server holds each daemon connection of the token to its grants, session
and panes, as it holds a pane, so its verbs, the panes it types into and its
events are those of a pane with the same grants. It refuses a stream the
token does not name: `attach` for `tuios connect` without `--call`,
`transfer` for `tuios cp`, `forward` for `tuios connect --forward`. It
refuses a forward to a port that is not in the ports of the token, before it
connects to the port. A token reaches no folder of this machine with
the `files` grant, since it has no pane folder. Revoke a token, or let it
expire, and the server ends its sessions within a second, so a resume cannot
bring them back.

**Resume.** After a lost connection, the client sends a resume token. The
token works only with the key or the agent token that got it, and only after
the client proves that key or gives that agent token again. The proof is
bound to the new connection, so a copy of an earlier connection cannot
resume the session. The token works only while the server holds the session.

## Relays

A relay passes TRP packets between a client and a server that the client
cannot reach directly, for example a server behind a NAT. Relays are
experimental. QUIC runs through the relay, so the pin check, the SSH key
proof and the resume are the same as on a direct connection.

tuios always tries the direct way first. It uses the relay when the direct way
fails or takes longer than one second. It then keeps looking for a direct way,
and moves the session to it when it opens. When the direct way is silent for
three seconds after you type, the relay carries the session again. A relay that
stops does not end a direct link.

The tuios project runs no relay. Run your own relay on a machine with a
public address:

```bash
tuios relay --listen :443 --url https://relay.example.net/tuios/relay --allow-nodes ~/relay-nodes
```

- **Your machines.** The `--allow-nodes` file names the machines that can use the
  relay, with one node id on each line. Without the file, no machine can use it.
  `tuios relay id` prints the two node ids of a machine: one as a client and one
  as a server. The relay reads the file again when it changes.
- **Other clients.** A client that is not in the file needs a ticket. The server
  signs the ticket when the client connects to it by its address. A ticket is
  not access to the server. The client still checks the pin and proves an SSH
  key.
- **The relay key.** Without `--cert` and `--key`, the relay makes a TLS
  key in the state folder of tuios and prints its pin. A client checks the
  relay key with that pin.
- **What the relay sees.** The relay cannot read or change the packets. It
  sees node ids, addresses, packet sizes and times. Its worst attack is to
  drop packets.
- **The log.** The relay writes the start of a node id, and no IP address. Use
  `--log-addresses` to write the addresses too.
- **Limits.** Each machine can send 2 MB/s, with a burst of 4 MB. One address
  can open 32 connections. A connection that sends no valid proof in 10 seconds
  is closed.
- **Behind a proxy.** With `--behind-proxy`, a reverse proxy ends TLS and passes
  the path `/tuios/relay` on. The relay then takes connections from this machine
  only. When the proxy has another address, such as in a container, name its
  network with `--proxy-from`.
- **STUN.** With `--stun :3478`, the relay tells each machine its public address
  over UDP. Two machines behind a NAT need this to find a direct way. Without
  it, they stay on the relay, unless one of them has an address that the other
  can reach. You can name another STUN server with `stun = "HOST:PORT"` next to
  the `url`. tuios uses no STUN server that you did not name.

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
config of the client, and the client node id of the machine in the
`--allow-nodes` file. Then `tuios connect tuios://NODE/SESSION` reaches the
server from any network. NODE is the node id of the server:

```bash
tuios connect tuios://NODE/work
```

A host in the `[hosts]` table can use a relay too. Set `transport = "trp"`, and
set `trp_addr` to an address or to the node id of the server. `tuios hosts` says
for each such host if the link is direct or goes through a relay.

The client keeps the last address, the relays and the ticket of each server in
`known_nodes` and `relay_tickets`, in the state folder of tuios. The screen
shows the path, such as
"Connected over quic through the relay relay.example.net:443, 40 ms". The
relay key of the client is `reach_key` in the state folder. It is not your
SSH key, and it gives access to nothing but the relay.

## Apps

An app reaches the daemon over TRP through `internal/trpclient`. Its
`Client` is a `daemonclient.Transport`. Each `Open` opens a daemon stream: a
new connection to the daemon's socket on the server. The app lists, follows
events, streams panes and answers for the person as on the local socket.

## Images

A kitty graphics image in a pane goes to the client by hash. The server
takes the image out of the pane output and keeps it aside, so a large image
does not push older output out of what the server keeps for a resume. An
image that a pane shows while the connection is down arrives when the client
comes back. The client keeps up to 256 MiB of images for the session, and the
server sends an image that the client holds as a reference only.

The server takes out images of 16 KiB or more that a program sends in the
output (`t=d`). It keeps up to 64 MiB of images for each attach. An image
past that stays in the output.

## Limits

- Host links use SSH unless you set `transport = "trp"` in the host table.
  Connect once over SSH before you change the transport.
  For an SSH alias or a different port, set `trp_addr`.
  If the daemon on the client machine is running, run `tuios config apply`
  in a terminal outside tuios.
  See [the host settings](CONFIGURATION.md#the-hosts-table).
- A client attaches to one machine. The client does not see the hosts of
  that machine.
- The server keeps a session with no connection for 24 hours by default.
  After that time, the client gets a new session. Set the time with
  `tuios server --hold` or with `daemon.trp_hold_minutes`. A hold of 0 keeps
  the session until the server stops.
- The server keeps the session only in memory. A restart of the server ends
  every session that it holds.
