# The TRP relay protocol (trp-relay/1)

Status: draft. Experimental. `tuios relay`, `tuios server` and the TRP
clients of tuios speak it. The SDKs do not.

This document can change without notice. It extends the tuios remote
protocol ([TRP.md](TRP.md)). The words MUST, MUST NOT, SHOULD and MAY are
to be read as in TRP.md section 1.1.

## 1. Introduction

A relay passes QUIC packets between two TRP peers that cannot reach each
other directly, for example a server behind a NAT. A relay is one process:
`tuios relay`. The person who owns the servers runs it. The tuios project
runs no relay.

A relay has three jobs:

1. It keeps a connection open to each server that homes on it.
2. It passes packets between a client and a homed server, by node id.
3. It answers STUN binding requests (RFC 8489) on UDP, so a peer learns its
   public address and port.

A relay sees node ids, IP addresses, packet sizes and timing. It cannot read,
change or make QUIC packets, because QUIC protects them end to end with the
pin check of TRP.md section 2.2. Its worst attack is to drop or delay
packets.

### 1.1. Terms

- **Node id**: the 32-byte Ed25519 public key of a peer. The node id of a
  server is its TRP server key (TRP.md section 2.2).
- **Relay key**: the Ed25519 key of a client on a relay. Its public key is
  the node id of the client. It is not the SSH key of the person.
- **Home**: a relay connection on which a server takes packets for its node id.
- **Machine**: a node in the allow file of the relay.
- **Guest**: a node that is not in the allow file. It needs a ticket.
- **Lane**: a number that a client chooses for one connection. All tuios
  processes of a machine share one relay key, and the lane tells them apart.

## 2. Carrier

A peer opens TLS 1.3 over TCP to the relay, then sends this HTTP request:

```
GET /tuios/relay HTTP/1.1
Host: relay.example.net
Connection: Upgrade
Upgrade: tuios-relay/1
```

The relay answers `101 Switching Protocols`. After that, both sides send
frames. The default port is 443. The path is configurable.

- The client checks the TLS key of the relay with the Web PKI, or with a pin
  that the person gave in the relay list.
- A relay MAY sit behind a reverse proxy that ends TLS. Section 4 tells how
  the proof works then.

## 3. Frames

A frame has the TRP framing (TRP.md section 3.1): a varint type, a varint
length and the body. A body is at most 2048 bytes. A receiver MUST close the
connection on a longer frame. A receiver MUST skip a frame of a type that it
does not know.

| Type | Name | Direction | Fields |
|---|---|---|---|
| 0x01 | RelayHello | peer to relay | `node` (32 bytes), `sig` (64 bytes), `home` (bool), `build`, `lane` |
| 0x02 | RelayWelcome | relay to peer | `max_packet`, `bytes_per_second`, `burst`, `keepalive_ms`, `stun_port` |
| 0x03 | Ticket | client to relay | one ticket (section 5) |
| 0x04 | Send | peer to relay | `dst` (32 bytes), `packet`, `lane` |
| 0x05 | Recv | relay to peer | `src` (32 bytes), `packet`, `lane` |
| 0x06 | PeerGone | relay to peer | `node` (32 bytes), `reason`: not homed, ticket refused or left, `lane` |
| 0x07 | Ping | both | 8 bytes |
| 0x08 | Pong | both | the body of the Ping |
| 0x09 | Health | relay to peer | one line of text. An empty line clears it |
| 0x0a | Restarting | relay to peer | `reconnect_in_ms`, `try_for_ms` |
| 0x0b | Close | both | `code`, `reason`. The sender closes the connection |

The bodies are protobuf messages, with the rules of TRP.md section 3.3. The
schema is `trp/proto/relay.proto`. Send and Recv share the message
`Packet`, whose `peer` is the destination in a Send and the source in a
Recv. A packet is at most 1984 bytes. Ping and Pong carry at most 32 bytes.

PeerGone reasons: 1 not homed, 2 ticket refused, 3 left. Close codes: 0
normal, 1 protocol error, 2 home refused, 3 replaced by a newer home, 4 idle,
5 shutdown, 6 busy.

`lane` in a Send names the connection of the client that a home answers. In a
Recv it names the connection that the packet came from. It is 0 for a home.

A peer that gets a known frame type in the wrong direction closes the
connection.

The first frame of a peer MUST be RelayHello. The relay sends RelayWelcome
when the proof of section 4 is valid. It sends no frame before that.

## 4. Proof of the node key

`RelayHello.sig` is an Ed25519 signature by the node key over:

```
"tuios-relay-auth/1" 0x00 relay-url 0x00 exporter
```

- `exporter` is the TLS exporter value (RFC 8446 section 7.5) with the
  label `EXPORTER-tuios-relay`, no context, 32 bytes. It is different for
  each TLS session, so a proof does not work on another connection.
- `relay-url` is the URL that the peer dialed, in a normal form: scheme,
  host in lowercase, port, path. The relay compares it with its own URL.
  Then a relay cannot replay a proof to another relay.
- Behind a reverse proxy that ends TLS, the relay cannot read the exporter.
  The relay then adds the header `Tuios-Relay-Auth: challenge` to its 101
  answer and sends a Ping with 32 random bytes before RelayHello. The peer
  signs those bytes in place of `exporter`. A peer that does not get the
  header signs the exporter and does not wait for a Ping.
- A relay behind a proxy takes the source address for its limits from the
  last `X-Forwarded-For` entry. It MUST drop a connection that does not come
  from the proxy, or a peer could write that entry itself.
- When the signature is not valid, the relay closes the connection. It does
  not say why.

## 5. Tickets

A machine needs no ticket. A ticket lets the relay key of a guest send to one
homed server. The server signs it
with its server key and gives it in `Welcome.relay_ticket` (TRP.md section
5.2). A ticket is 137 bytes:

```
ticket  = version(1) issuer(32) subject(32) expiry(8) sig(64)
version = 1
issuer  = the node id of the server
subject = the node id of the client (Hello.relay_key)
expiry  = Unix seconds, big endian
sig     = Ed25519(issuer key, "tuios-relay-ticket/1" 0x00 version issuer subject expiry)
```

A client sends the Ticket frame before its first Send to the issuer. The
relay accepts the ticket when all of these are true:

- The issuer is in the allow file.
- The subject is the node id that proved itself on this connection.
- The expiry is in the future.
- The signature is valid.

Otherwise the relay sends PeerGone with the reason "ticket refused". The
relay checks the subject, the expiry and the issuer before the signature.

- A ticket is not access to the server. The server still checks its pin and
  the SSH key proof of TRP.md section 5.3. A ticket only stops strangers
  from using the bandwidth of the relay and the handshake time of the
  server.
- A server SHOULD set the expiry to 30 days. Each Welcome gives a new
  ticket.
- A stolen ticket is not useful without the relay key of its subject.

## 6. Homing

`RelayHello.home` true asks the relay to send packets for the node id to
this connection.

- The relay accepts a home only for a node id in its allow file. The file is
  empty by default, so nobody can home.
- When a node leaves the allow file, the relay closes its home at the next
  keepalive.
- A second home connection for the same node id replaces the first.
- A machine that does not home can send to each homed node. A guest can send
  only to the homed nodes for which it gave a ticket.
- A second connection of a client with the same lane replaces the first.
- When the destination of a Send is not homed, the relay sends PeerGone
  with the reason "not homed". A guest with no ticket for it always gets "ticket
  refused", so a stranger does not learn which servers are connected.
- A homed server answers a client with Send to the node id of the client.
  The relay passes it only when that client may send to the server.
  Otherwise the server gets PeerGone "not homed", so the relay does not
  show which clients are connected.
- The relay sends at most one PeerGone a second for a node to one
  connection, except the answer to a Ticket frame.
- When a homed server leaves, each connection with a ticket from it gets
  PeerGone "left".

## 7. Limits and keepalive

A relay SHOULD use these limits. It gives the first one in RelayWelcome.

- Per node, over all its connections: a token bucket of 2 MB/s with a burst of
  4 MB. The relay drops a packet over the limit.
- Per node: at most 16 connections that do not home.
- Per connection: at most 8000 frames a second, 64 destinations and 16 Ticket
  frames a minute. The relay reads a faster connection more slowly. A guest with
  no valid ticket gets 50 frames a second, and the relay ends its connection
  when it sends more.
- Per source address: at most 32 connections and 120 new connections a minute.
  One address is an IPv4 address or an IPv6 /56.
- At most 128 connections that did not prove a node key. When there are more,
  the oldest one ends. Each one has 10 seconds for a valid RelayHello.
- At most 128 guests with no valid ticket. When there are more, the oldest one
  ends. Each one has 10 seconds for a valid ticket.
- At most 2048 connections.
- At most 256 frames in the queue to one receiver, and 16 MiB in all queues.
- When all queues are full, the relay ends the receiver that has taken nothing
  for the longest time, if that is a second or more.
- When the queue to a receiver is full, the relay drops the packet, as UDP
  does. QUIC sends it again.

Each side sends Ping every 30 seconds. After two intervals with no frame,
a side closes the connection.

Before a relay stops, it sends Restarting. A peer then connects again after
`reconnect_in_ms`, and tries for at most `try_for_ms`. A peer MUST cap the time
and MUST NOT connect again at once, whatever the relay asks for.

## 8. STUN

A relay MAY answer STUN binding requests (RFC 8489) on a UDP port. It gives the
port in `stun_port` of RelayWelcome. 0 says that it does not answer. A peer
sends them from the socket that also carries its QUIC packets, because a
NAT maps each socket on its own. The answer gives the reflexive candidate
of TRP.md section 4.4.

The relay answers only a request that is at least as long as the answer, 44
bytes, and at most 500 requests a second. So a false source address cannot make
a flood larger.

## 9. Security considerations

- A relay cannot read or change TRP traffic. A peer MUST NOT trust a
  relay for anything other than to pass packets.
- A proof signs the TLS exporter and the relay URL, so a relay cannot use a
  proof on another relay or on another connection.
- Only a node in the allow file can home. Only such a node, or a client with a
  ticket from the server, can send to a server.
- The log of a relay has no IP addresses unless the person asks for them.
- A relay learns who talks to whom, and when. Run your own relay. A direct
  path ends the relay's view of the traffic size.
