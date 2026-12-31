# The tuios remote protocol (TRP)

Status: draft. Experimental. Version 1.

This document can change without notice. Do not depend on it for a stable
product. tuios ships TRP behind `tuios connect` and `tuios server --listen`.
Both are off by default.

## 1. Introduction

TRP connects a tuios client to a tuios server across a network. The client
can be the tuios terminal UI, an agent, or a program that uses an SDK. The
server is the tuios daemon.

TRP carries the same work as the local socket of tuios: the JSON verbs, the
events, pane output and input. It adds these properties:

- A busy pane or a file transfer does not delay typing in another pane.
- A session continues after a network change or a lost link.
- An agent can connect with a short-lived token that has limited scopes
  (section 5.3.1).

### 1.1. Terms

The words MUST, MUST NOT, SHOULD, SHOULD NOT and MAY are to be read as in
RFC 2119 and RFC 8174, when they are in capitals.

- **Client**: the side that opens the connection.
- **Server**: the side that accepts the connection. It holds the sessions.
- **Peer**: the client or the server.
- **Stream**: an ordered and reliable byte stream inside the connection.
- **Datagram**: an unreliable message inside the connection.
- **Frame**: the unit of data on a stream or in a datagram. Section 3
  defines it.
- **Pane id**: the id of a pane, as the tuios verbs give it.

### 1.2. Sources of truth

- The schema of every message is `trp/proto/tuios.proto`. It uses the
  protobuf wire format, proto3.
- The test vectors are in `trp/testdata/vectors`. Section 13 describes them.
- When this document and the schema differ, the schema is correct for field
  numbers and types. This document is correct for behaviour.

### 1.3. What version 1 builds

The Go implementation supports node ids and node id URIs (sections 2.2 and 2.4).
It also supports verbs and events (6.1 and 6.2), images (8), file transfer and port forwarding (9).
It uses QUIC (2.1) with TCP fallback (2.3).
Sections 3, 4.1 to 4.3, 5, 7.1 to 7.4, 10 and 11 describe its other features.
`tuios connect` uses screen state sync (7.3) by default.
Pass `--state-sync=false` to turn it off.

The schema defines `Agent` (6.3) and `Presence` (7.5).
The Go peers do not send those frames.
Sections 2.5 and 4.4 describe paths through a relay and direct paths between
peers. `tuios relay`, `tuios server` and the Go client support them, except the
port mappings of section 4.4. The SDKs do not.
See [TRP-RELAY.md](TRP-RELAY.md).

The Python SDK in `trp/sdk/python` implements sections 2.1, 2.2, 3 to 5,
6.1, 6.2, 7.1, 7.2, 7.4, and 10. It does not implement the TCP fallback of
section 2.3 or screen state.

The Rust SDK in `trp/sdk/rust` implements sections 2.1, 2.2, 3 to 5, 6.1,
6.2, 7.1, 7.2, 7.4, and 10. It does not implement the TCP fallback of section
2.3 or screen state.

The TypeScript SDK in `trp/sdk/typescript` uses the TCP carrier (section 2.3) in Node.
It supports verbs, events, pane input and output, and session resume.
It does not support QUIC, screen state or 0-RTT.

## 2. Transport

### 2.1. QUIC

A client SHOULD connect with QUIC version 1 (RFC 9000), TLS 1.3 and the ALPN
value `tuios/1`. A client MUST close a connection when the server does not
agree to `tuios/1`. QUIC datagrams (RFC 9221) are on. A client MAY use
0-RTT data when it holds a session ticket from the server. Section 5.4 limits
what 0-RTT data can carry. A server that started again cannot read the ticket
and refuses the 0-RTT data. A client that sent 0-RTT data MUST then send its
control stream again, from StreamOpen and Hello, on the same connection.

### 2.2. Server key

The server proves its identity with a key pin. There is no certificate
authority. The pin is the SHA-256 of the DER SubjectPublicKeyInfo of the
server key. Its text form is `SHA256:` and the unpadded base64 of the hash.

The server key is an Ed25519 key. Its 32-byte public key is the node id of
the server. The text form of a node id is lowercase base32 (RFC 4648) with
no padding: 52 characters. A client that knows the node id derives the pin
from it, and checks the pin as this section says. The DER
SubjectPublicKeyInfo of an Ed25519 key is the 12 bytes
`302a300506032b6570032100` and the 32-byte key.

A node id has one text form. A peer MUST refuse text whose last character
holds bits that are not 0, and text in upper case. For example, the public
key of RFC 8032 section 7.1, test 1
(`d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a`) has
the node id `25njqamcweflpvkl73j4szahhihoc4xt3ktcgjnpaingr5yhkena`.

- The client MUST know the pin before it connects. Section 5.5 tells how it
  gets the pin.
- The client MUST check the pin on every handshake, also on a resumed TLS
  session. It MUST close the connection when the key of the server has
  another pin.
- TLS still checks the CertificateVerify signature of the server. Only the
  holder of the private key can complete the handshake.

### 2.3. Fallback to TCP

When QUIC fails, a client MAY use TLS 1.3 over TCP, with the same ALPN value
and the same pin check. A client SHOULD start the TCP attempt 250 ms after
the QUIC attempt, unless QUIC is ready. The client keeps the connection that
is ready first. A client SHOULD remember a QUIC failure per host for 24
hours, and use TCP directly in that time.

Over TCP, all streams share one TLS stream with a multiplex layer. Each
record of the layer is a 9-byte header and a payload:

```
byte 0     record type
bytes 1-4  stream id, big endian (0 for the connection)
bytes 5-8  payload length, big endian, at most 65536
```

| Type | Name | Payload |
|---|---|---|
| 1 | open | none. The sender opens the stream |
| 2 | data | stream bytes, at most 16384 |
| 3 | fin | none. The sender sends no more data on the stream |
| 4 | reset | none. The sender stops both directions of the stream |
| 5 | window | 8 bytes: the absolute receive limit of the stream, or of the connection on stream 0 |
| 6 | datagram | one datagram, on stream 0 |
| 7 | close | 8-byte code and a reason of at most 1024 bytes, on stream 0. The sender closes the connection |
| 8 | stop | none. The receiver reads no more of the stream |
| 9 | ping | 8-byte sequence number, on stream 0 |
| 10 | pong | the sequence number of the ping, on stream 0 |

- The client opens odd stream ids and the server opens even stream ids.
  Each side uses its ids in rising order.
- Each side starts with a window of 1 MiB per stream and 16 MiB per
  connection. A sender MUST NOT send data past the window of the receiver.
- While data flows, each side sends a ping every 200 ms. While bulk data
  flows, it sends the next ping when the pong comes back, if the round trip
  was at least 5 ms. The round trip then includes the queue in the send
  buffer of the kernel and on the path.
- A receiver MUST close the connection when a record breaks these rules,
  because it cannot trust the byte stream after that.

### 2.4. URI

A TRP server has the URI `tuios://host[:port]/session`. The session part is
optional. Without it, the server picks the default session.

When the host part is 52 characters of the base32 alphabet, it is a node
id. The client then reaches the server by the paths of section 2.5, from
the relays and addresses that it keeps for the node. A URI with a node id
has no port. A URI never names a relay. The client takes the relays of a
node from its own state.

### 2.5. Reach through a relay

A peer that sets caps bit 1 can carry QUIC packets through a relay and
over direct UDP paths. The relay protocol is in
[TRP-RELAY.md](TRP-RELAY.md). QUIC sees one address for the peer: its node
id. Each QUIC packet goes on the best path that works. The rules of
sections 2.1 to 2.3 do not change. The pin check and the key proof are the
same on every path.

On the UDP socket of a peer, a packet whose first two bits are 0 is not a
QUIC packet. It is a STUN message (RFC 8489) or a punch packet
(section 4.4). A peer MUST NOT pass these packets to QUIC. A peer MUST pass
every other packet to QUIC.

## 3. Frames

### 3.1. Format

Every stream carries a sequence of frames. Every datagram holds one or more
whole frames. A frame is:

```
frame = type:varint length:varint body:length bytes
```

- A varint is the protobuf varint: unsigned LEB128, at most 10 bytes, for a
  64-bit value.
- A sender MUST write each varint in its shortest form. A receiver MUST
  refuse a frame header with a longer varint. This rule gives each frame one
  byte form.
- `length` is the length of the body in bytes. It MUST NOT be more than
  1048576 (1 MiB). A receiver MUST refuse a longer frame, and MUST end the
  stream, because it cannot find the next frame.
- The body is a protobuf message of the type that `type` names, except for
  PaneOutput. The body of PaneOutput is raw VT bytes.

A sender splits a payload that is more than 1 MiB into more than one frame.

### 3.2. Frame types

| Type | Name | Body | Section |
|---|---|---|---|
| 0x01 | StreamOpen | StreamOpen | 4 |
| 0x02 | Error | Error | 11 |
| 0x03 | Ping | Ping | 10 |
| 0x04 | Pong | Pong | 10 |
| 0x05 | Paths | Paths | 4.4 |
| 0x08 | Hello | Hello | 5 |
| 0x09 | Welcome | Welcome | 5 |
| 0x0a | Auth | Auth | 5 |
| 0x0b | AuthResult | AuthResult | 5 |
| 0x10 | Verb | Verb | 6 |
| 0x11 | VerbResult | VerbResult | 6 |
| 0x12 | Event | Event | 6 |
| 0x20 | PaneOutputHeader | PaneOutputHeader | 7 |
| 0x21 | PaneOutput | raw VT bytes | 7 |
| 0x22 | PaneState | PaneState | 7.3 |
| 0x23 | PaneStateAck | PaneStateAck | 7.3 |
| 0x24 | Input | Input | 7.4 |
| 0x25 | InputAck | InputAck | 7.4 |
| 0x26 | Presence | Presence | 7.5 |
| 0x30 | ImageBegin | ImageBegin | 8 |
| 0x31 | ImageChunk | ImageChunk | 8 |
| 0x32 | ImageRef | ImageRef | 8 |
| 0x33 | ImageHave | ImageHave | 8 |
| 0x38 | TransferOffer | TransferOffer | 9 |
| 0x39 | TransferAccept | TransferAccept | 9 |
| 0x3a | TransferChunk | TransferChunk | 9 |
| 0x3b | TransferEnd | TransferEnd | 9 |
| 0x40 | Agent | Agent | 6.3 |
| 0x48 | ForwardOpen | ForwardOpen | 9.1 |
| 0x49 | ForwardData | ForwardData | 9.1 |

The schema repeats these numbers in the enum `FrameType`.

A receiver MUST skip a frame of a type that it does not know. The length
makes this possible. A new frame type in version 1 MUST be safe to skip.

### 3.3. Messages

- A receiver MUST ignore fields that it does not know.
- A sender MUST write fields in field number order, with the proto3 rules
  for default values. Then the bytes of a message are canonical. The test
  vectors use this form.
- A sender MUST NOT send groups (wire types 3 and 4). A sender MUST NOT
  send a known field with a wire type other than the schema gives.
- A codec decodes all valid protobuf input, as section 13 tests: fields in
  any order, a field more than one time, groups, and known fields with the
  wrong wire type. A peer MAY refuse a message with groups or with a known
  field in the wrong wire type. The Go session layer refuses it.
- A receiver MUST refuse a string field that is not valid UTF-8.
- A receiver MUST refuse a field that is longer than its limit. The schema
  gives the limits in the comments of the fields. A refused message on the
  control stream closes the connection with the code PROTOCOL.

## 4. Streams

### 4.1. StreamOpen

The first frame of every stream MUST be StreamOpen. It names the family of
the stream and its target. Its body MUST NOT be longer than 256 bytes, and
the receiver MUST get it in 10 seconds.

- When the first frame is not a valid StreamOpen, the receiver resets the
  stream.
- When the family is not one that the receiver knows, the receiver sends
  Error with the code PROTOCOL on the stream and closes the stream. The
  connection stays open.

| Family | Value | Opened by | Direction | Target |
|---|---|---|---|---|
| control | 1 | client | both | none |
| events | 2 | server | server to client | none |
| pane-output | 3 | server | server to client | `pane` |
| input | 4 | client | both | `pane` |
| graphics | 5 | server | server to client | `transfer` holds the image id |
| transfer | 6 | either | both | `transfer` |
| forward | 7 | either | both | `transfer` holds the forward id |
| attach | 8 | client | both | `transfer` holds the attach id, and `link` the hub's statement on a host link |
| daemon | 9 | client | both | none |
| pane-state | 10 | server | server to client | `pane` |
| link | 11 | client | both | `link` holds the hub's statement |
| link-bulk | 12 | client | both | `link` holds the hub's statement |

Graphics, transfer, forward and link-bulk streams are the bulk lane (section 10).

A pane-state stream carries PaneState frames that are too large for a
datagram (section 7.3). The server opens a new one for each large state
and closes it after the frame.

A daemon stream carries the bytes of one connection to the daemon's local
socket, both ways, after its StreamOpen. An app speaks the verb protocol of
that socket on it. A daemon stream ends with its connection and does not
resume.

A link stream carries one stream of a host link: the bytes of one
connection to the daemon, made the way `tuios stdio-proxy` makes it for a
stream of an SSH link. `link` is a JSON object of at most 192 bytes with
the optional keys `human` (bool), `from` (the name the hub gives for
itself) and `half_close` (bool). A link-bulk stream is the same and carries
file bytes. The first frame from the server on a link stream is Error. The
code OK says that the server took the stream, and the daemon bytes follow.
Another code is a refusal, and the server closes the stream. The client
can write before the answer comes, so a link stream costs no round trip.
With `half_close`, each end passes on a close of its write side as a FIN
and keeps reading. A link stream ends with its connection and does not
resume.

A host link can also attach. A hub that sets caps bit 18 in Hello, and gets
it back in Welcome, puts `link` with `human` and `from` in the StreamOpen
of each attach stream and of each input stream of that attach. The server
then connects the attach to the daemon the way it connects a link stream.
So the attach has the rights that the `[hosts]` table gives the hub, and a
`human_nonce` from it works on the link streams of the same session. A
server MUST refuse `link` on an attach from a client without the bit. It
does not give the bit to an agent token, or to a key that is forced to
`tuios stdio-proxy`. Bit 17 is retired. It was the same without `link`.

### 4.2. The control stream

The client opens the control stream first. Hello, Auth, AuthResult, Welcome,
Ping, Pong, Paths, Verb and VerbResult go on it.

### 4.3. Datagrams

QUIC datagrams are on, and the TCP carrier has datagram records. A datagram
holds one frame. PaneState and PaneStateAck go in datagrams (section 7.3).
The plan is to send Presence in datagrams too. Input MUST NOT go in a
datagram, because keys must arrive, and in order. A peer drops a datagram
that it cannot decode, or whose frame type it does not expect.

### 4.4. Direct paths

With caps bit 1 in Hello and in Welcome, each peer MAY send Paths on the
control stream after Welcome. A peer MUST NOT send Paths before Welcome.
Then a peer gives its addresses only to a peer that passed the pin check
and the key proof. A peer that gets Paths before Welcome closes the
connection with the code PROTOCOL.

- `generation` rises with each Paths that a peer sends. A receiver keeps
  only the candidates of the highest generation, and drops a Paths with a
  generation that is not higher.
- `candidates` holds at most 16 addresses. Each `ip` is 16 bytes, an
  IPv6 or IPv4-mapped address. Each `port` is from 1 to 65535. `kind`
  says where the peer found the address: local, reflexive (a STUN answer),
  observed (a pong) or mapped (NAT-PMP or PCP).
- On a new generation, a peer sends pings to each candidate, at most 5 per
  candidate. A peer MUST NOT send more than 5 pings to one candidate for
  one generation, and MUST NOT send pings to more than 16 candidates.
- A peer sends a pong only to the source address of the ping, never to an
  address in a packet.

A punch packet goes on the UDP socket of the peer, outside QUIC:

```
ping     = magic(4) type(1)=1 role(1) id(8) txid(12) pad(18) mac(16)
pong     = magic(4) type(1)=2 role(1) id(8) txid(12) observed(18) mac(16)
magic    = 3d 54 52 50 ("=TRP")
role     = 0 from the client, 1 from the server
id       = names the connection, so a peer checks one MAC for a packet
txid     = 12 random bytes of the ping. A pong repeats them
observed = the source address of the ping: 16-byte IPv6 or IPv4-mapped
           address, then a 2-byte big-endian port
pad      = zero bytes. A ping is as long as a pong (60 bytes)
mac      = the first 16 bytes of HMAC-SHA256(K, all bytes before mac)
id, K    = the TLS exporter value with the label EXPORTER-tuios-path,
           no context, 40 bytes: the id is the first 8, K is the other 32
```

- K and id are different for each connection, and only the two peers know K.
- A peer MUST drop a punch packet with a MAC that is not valid, with the
  role of the peer itself, or a pong for a txid that it did not send in
  the last 5 seconds.
- A valid pong confirms a direct path. A ping alone does not.
- A peer with no direct path MAY answer a valid ping with a ping of its own to
  the same source. This opens a path to a peer behind a NAT that no STUN
  server named. A peer sends at most one such ping each 50 ms.
- A peer MUST NOT ping a loopback, link-local, multicast or unspecified address
  that the other peer names.

The QUIC connection does not notice the path. A peer sends its QUIC packets on
its direct path once that is confirmed, and through the relay before. It takes a
QUIC packet on this socket only from an address that sent it a valid punch
packet. When a peer hears nothing on the direct path for one second while it
sends, it pings the path. After three pings with no answer it sends through the
relay again, and sends a new Paths. With no relay connected, it stays on the
direct path.

## 5. Session setup

### 5.1. Order

1. The client opens the control stream. It sends StreamOpen with the family
   control, then Hello.
2. The client MAY send Verb frames right after Hello, before the TLS
   handshake is complete (section 5.4).
3. When the TLS handshake is complete, the client sends Auth.
4. When the server refuses the key, it sends AuthResult with `ok` false.
   The client MAY then send Auth for another key.
5. When the server accepts the key, it sends Welcome. The session is open.

The client sends steps 1 and 2 together, with no wait for the server.

- The server MUST get StreamOpen and Hello in 10 seconds. It MUST get the
  first Auth in 30 seconds after Hello. The whole setup MUST be complete in
  60 seconds. The time is long enough for an ssh-agent confirm prompt or
  the touch of a hardware key.
- Before Welcome, the server takes only the control stream. It resets any
  other stream that the client opens.
- The server reads at most 16 Verb frames before Auth. One more closes the
  connection with the code PROTOCOL.
- The server limits the connections that have no Welcome yet: 64 in all and
  8 for each IP address (each /56 for IPv6). It closes a connection over a
  limit at once. The last 16 of the 64 are only for an address that has no
  such connection, so a few busy addresses cannot lock out a new client.
- After 8 failed setups from one address in a minute, the server refuses new
  connections from that address for a time that starts at 1 second and grows
  up to 30 seconds. A refused key and a broken rule are failed setups.
- The server looks up the key of an Auth before it checks the signature.
  It checks the signature for every key, also for a key it does not take.
  A refusal before the signature verifies MUST NOT tell the peer whether
  the server takes the key. The Go module sends "the key proof does not
  verify" for each. It sends the reason for a refused key only after the
  signature verifies.
- The server MUST refuse an Auth that arrives before the TLS handshake is
  complete.
- The server accepts at most 8 Auth frames on one connection. After that, it
  closes the connection with the code NOT_AUTHORIZED.
- Any other frame type before Welcome closes the connection with the code
  PROTOCOL.
- When the setup fails, the server closes the connection with a code from
  section 11.

### 5.2. Hello and Welcome

- `Hello.version` is 1. The server closes the connection with the code
  PROTOCOL when it does not speak that version.
- `caps` in Hello and Welcome is a bit set of optional features. A peer
  MUST ignore a bit that it does not know. The server sets in Welcome only
  the bits that it also sets in Hello.

  | Bit | Value | Feature |
  |---|---|---|
  | 0 | 1 | Screen state (section 7.3) |
  | 1 | 2 | Reach: relay and direct paths (sections 2.5 and 4.4) |
  | 2 | 4 | Input acks on the pane output (section 7.4) |
- `Hello.build` names the client, such as its tuios version.
- `Hello.relay_key` is the 32-byte node id of the client on a relay. It
  is empty when the client uses no relay. It is not the SSH key of the
  person. A server sends a relay ticket only for this key.
- `Hello.resume_token` and `Hello.panes` ask for a resume (section 7.2).
- `Welcome.session_id` is the 16-byte id of the session. A client MUST
  refuse a Welcome with an id of another length.
- `Welcome.resume_token` is the token for the next resume.
- `Welcome.principal` is the SHA256 fingerprint of the accepted key, as
  `ssh-keygen -l` prints it. For an agent token, it is `token:` and the id
  of the token.
- `Welcome.scopes` are the scopes of the accepted agent token. A client can
  use them to hide what it cannot do. They are empty for an SSH key.
- `Welcome.node` is the 32-byte node id of the server. A client MUST
  refuse a Welcome whose `node` does not give the pin that the client
  checked, and close the connection with the code PROTOCOL. A client that
  knew only the pin MAY keep the node id after this check.
- `Welcome.relays` lists the relay URLs that the server homes on, at most 3.
- `Welcome.relay_ticket` is a ticket for `Hello.relay_key`
  (TRP-RELAY.md section 5), when the client sent a key and the server has a
  relay. Each Welcome gives a new ticket.
- A peer refuses a `relay_key` or a `node` that is not empty and not
  32 bytes, more than 3 relays, a relay URL longer than 512 bytes, and a
  `relay_ticket` that is not empty and not 137 bytes.

### 5.3. Authentication

The client proves that it holds an SSH key. `Auth.sig` is an sshsig blob
(PROTOCOL.sshsig in OpenSSH) with these values:

- The namespace is `tuios-trp-auth`.
- The signed data is the TLS exporter value (RFC 8446, section 7.5) with the
  label `EXPORTER-tuios-auth`, no context and a length of 32 bytes.

The exporter value is different for each TLS session, so a proof is useless
on another connection. A signature for another use, such as a git commit,
has another namespace and does not verify.

The server MUST check the signature. It MUST then check that the key is
allowed, for example in an OpenSSH `authorized_keys` file. When either
check fails, it sends AuthResult with `ok` false and a reason in
`message`.

A server MUST NOT give a key more than its `authorized_keys` line allows.
The tuios server skips a line with an option other than
`no-agent-forwarding`, `no-x11-forwarding` and `no-user-rc`, with one
exception. A line with `command="... tuios stdio-proxy [--as NAME]"`, and
`restrict`, `no-pty` or `no-port-forwarding`, allows link and link-bulk
streams only. The server refuses every verb and every other family of such
a key. With `--as NAME`, the daemon takes NAME as the hub and ignores
`from`. A key with any other forced command cannot connect. An agent
token cannot open a link stream.

#### 5.3.1. Agent tokens

An agent or a script that holds no SSH key of the user can give an agent
token in `Auth.token` in place of `Auth.sig`. The server issued the token
earlier, with a list of scopes and an expiry. The client sets `sig` or
`token`, never both. The server closes the connection with the code
PROTOCOL when an Auth has both or neither.

A token is a bearer secret: anyone who holds it can use it until it expires
or the server revokes it. TLS with the pinned server key keeps it secret on
the network. A client MUST NOT send a token on a connection whose server key
it did not check.

The server MUST:

- Compare the secret part of the token in constant time, and keep only a
  hash of it.
- Refuse a token that is unknown, expired or revoked.
- Refuse a token with no scope. A token grants only what its scopes name,
  so a token with no scope would grant nothing.
- Refuse a token whose scopes a client cannot read in Welcome: an empty
  scope, a scope over 64 bytes, or more than 64 scopes.
- Refuse each request that the scopes do not allow: a verb, a stream family
  or an event. A family that the server does not know how to scope is
  refused.
- Close the connection of a token that expires or that the server revokes
  while the connection is open, and not resume its session.

The meaning of each scope is for the server application. `Welcome.scopes`
tells the client what it got.

A resume token (section 7.2) is bound to the agent token, as it is bound to
a key for a key proof. A resume token of an agent token session does not
resume with a key, and the reverse. A resume needs the agent token again, so
a revoked token cannot resume its session.

### 5.4. Verbs before Auth

The frames before Auth can be 0-RTT data, and an attacker can replay 0-RTT
data. The server answers a Verb before Auth only when both of these are
true:

- Hello holds a valid resume token (section 7.2). The server checks the
  token, but not yet the key or the agent token that it is bound to.
- The verb is on the early list of the server. The default list is
  `version`, `list-verbs` and `ping`.

The server does not know the principal or the scopes before Auth, so an
early verb MUST NOT depend on them: it answers only what any client of the
server may know.

For any other Verb before Auth, the server sends VerbResult with this
`error`: "this verb is not allowed before authentication". The client then
sends the verb again after Welcome.

A verb on the early list MUST NOT change state. It MUST NOT show pane
content, windows or mail.

### 5.5. Bootstrap and key pins

On the first contact, the client gets the pin of the server through SSH. All
later connections check the pin and go directly to TRP. The commands that do
this are not built yet.

## 6. Verbs and events

### 6.1. Verbs

`Verb` carries one JSON verb of tuios. `name` is the verb. `params` is
its params object as JSON. The verbs, their params and their results are
the same as on the local socket (docs/protocol-verbs.md).

- `id` MUST be unique on the connection, for the life of the request.
- The server answers with `VerbResult` with the same `id`.
- When the verb fails, `error` holds the error text. Otherwise `result`
  holds the result as JSON.

### 6.2. Events

The server sends events on the events stream. The client asks for them with
the `subscribe` verb, with the same params as on the local socket.

`Event.json` is the event object as `subscribe` sends it. The other fields
repeat parts of it, so a client can filter without a JSON parse.
`agent_state` is set for an `agent-state` event.

When the server drops events, it sends an Event with `gap_reason` set. A
client that needs every event then reads the state again with a verb.

### 6.3. Agents

The Agent frame carries one of: AgentStart, AgentState, Approval or Mail. Each
of these also exists as a JSON verb or event. Version 1 defines the messages
so that later versions can move agent traffic off JSON. A version 1 peer MAY
use the JSON verbs only.

## 7. Panes

### 7.1. Pane output

The server opens one pane-output stream for each pane that the client
watches. After StreamOpen, the first frame is PaneOutputHeader. Then
PaneOutput frames follow, with the raw output of the pane. A PaneOutput body
is at most 32 KiB.

`seq` is the offset of a byte in the output of the pane, from the start of
the pane. `PaneOutputHeader.seq` is the offset of the first byte of the
next PaneOutput frame. The client adds the length of each PaneOutput body to
know the offset of the next one. With caps bit 2, an InputAck frame can come
before a PaneOutput frame (section 7.4). A client skips other frame types on
this stream.

A PaneOutput frame with an empty body is a mark at the offset of the next
byte. A mark takes no bytes. The server sends a mark where an Attach message
for the pane has that offset in `pane_seq` and replaces the screen of the
pane. The client holds the output after the mark until it has handled that
message. A client that does not use marks skips the empty frame. A new
stream does not send again a mark at its first offset.

The server keeps the newest output of each pane in a ring. When a client
falls so far behind that the ring drops bytes that the server did not send,
the server ends the stream. It then opens a new pane-output stream for the
pane, from the oldest byte that it holds, with `PaneOutputHeader.gap` set.

`PaneOutputHeader.replay` is empty, or VT bytes that draw the screen of the
pane at `seq`. The bytes start with RIS and are for a terminal of the size
of the pane. A client that gets a replay resets its copy of the pane, hands
on the replay, and then the output from `seq`. A replay is at most the
frame limit. The server sends one only to a client that set caps bit 0.

### 7.2. Resume

To resume, a client opens a new connection. In Hello, it sends the
`resume_token` of its last Welcome, and in `panes` the offset after the
last byte that it holds for each pane.

- When the token is valid and bound to the key or the agent token that the
  client proves, and the server still holds the session, the server
  continues the session. `Welcome.session_id` is the earlier id and
  `Welcome.resumed` is true.
- Otherwise the server starts a new session. It does not send an error. A
  server MUST NOT set `Welcome.resumed` for a session whose state it lost,
  for example after its detach grace or after it started again. The client
  then knows that its streams, its pane offsets and its input numbers are of
  no use.
- For each pane, the server sends the bytes after the offset of the client
  when the ring still holds them. When it does not, it starts at the oldest
  byte that it holds and sets `PaneOutputHeader.gap`. The client then
  needs the screen in another way. With caps bit 0, the server sends screen
  state or a replay (sections 7.1 and 7.3) instead.
- The client sends again each Input that the server did not acknowledge
  (section 7.4).

A resume token is opaque to the client. The server MUST bind it to the key
or the agent token of the client and to the session, and MUST protect it
from changes, for example with an HMAC. An agent token is bound by its id,
so the server MUST NOT use an id again. The server MUST NOT resume a session
that it no longer holds, so a token never outlives the session it names. A
server that resumes every valid token SHOULD give it an expiry of at most 24
hours. A server that checks that it still holds the session MAY give a later
expiry, so a session it holds for longer can still resume. Each Welcome gives
a new token. A token alone does not open a
session: the client must prove its key or give its agent token again on each
connection, and the server takes the scopes of the agent token from that
check, not from the session.

### 7.3. Screen state

Screen state needs caps bit 0 in Hello and in Welcome. Without it, the
server sends pane output only.

PaneState is the screen of a pane as a difference from a state that the
client acknowledged. `new_seq` is the output offset (section 7.1) that the
screen shows. `base_seq` names the base state. A `base_seq` of 0 means the
whole screen.

- A PaneState goes in a datagram when its frame is at most 1000 bytes.
  Otherwise it goes on a pane-state stream (section 4.1).
- The client MUST apply a PaneState only on the state at `base_seq`. When
  it does not hold that state, it drops the PaneState. It keeps but does
  not draw a PaneState whose `new_seq` is lower than the output it holds.
- The client first moves its rows up by `scrolled`. Then it replaces each
  row in `rows`. A run gives text at a column in a style from `styles`.
  The cells of a row that no run covers are blank, in the default style.
- After it applies one, the client sends PaneStateAck in a datagram, with
  `new_seq` in `seq`.
- The client also sends PaneStateAck with `output` set to the offset after
  the last pane output byte that it holds. It sends it at most every 20 ms
  while output arrives.
- The server makes each new PaneState from the newest state that the client
  acknowledged. Datagrams can be lost, so the server sends the newest
  difference again when no ack arrives. It sends a whole screen when no ack
  comes for a long time.

The client refuses a PaneState with `cols` or `rows_total` of 0, above the
limits of the `state` package, a row past `rows_total`, runs out of order,
or a style index past `styles`.

When to switch is the choice of the server. tuios does this:

1. It sends pane output while the client keeps up.
2. A pane falls behind when 16 KiB or more of its output is not
   acknowledged, and the oldest of it is older than the smallest RTT plus
   150 ms. The server then aborts the pane-output stream and sends screen
   state, at most every half RTT.
3. When the client acknowledged the newest state and the pane was quiet for
   the RTT, and at least 200 ms, the server opens a pane-output stream again.
   Its header holds a replay of the whole terminal state, so modes and
   scrollback that a PaneState does not carry come back.

A client shows the newest screen on a slow link, and it does not get every
byte. Scrollback that went past during screen state is not sent.

Predictive echo is a client feature and needs no frame. The tuios client
draws a typed key before the echo comes back when the round trip is longer
than 30 ms (`tuios connect --predict`, on by default). It underlines a key that the server did not echo yet. It
removes a key that the server did not echo in time.

### 7.4. Input

The client opens one input stream for each pane that it types into, and
sends Input frames on it. `seq` numbers the Input frames of a pane in one
session, from 1.

- The server writes `data` to the PTY in `seq` order.
- The server MUST drop an Input with a `seq` that it wrote before. Then the
  client can send input again after a resume, with no risk to type it two
  times.
- An Input with a `seq` above the next one is a protocol error. The server
  ends the stream. It never drops input silently.
- After each Input, the server sends InputAck with the highest `seq` that
  it wrote.
- With caps bit 2 in Hello and in Welcome, the server MAY send that
  InputAck on the pane-output stream of the pane, in the same write as the
  next PaneOutput frame. The echo of a key and its ack then go in one
  packet. The server then MAY skip the InputAck on the input stream that
  this one covers. When no output follows within 50 ms, the server sends
  the InputAck on the input stream.
- The client keeps each Input until an InputAck covers it. On a new input
  stream, it first sends all Input frames that it still keeps.
- A client MUST NOT drop an Input that it gave a `seq` and that no InputAck
  covers: the next Input would be above the next `seq` of the server. A
  client that can keep no more input gives new input no `seq` and does not
  send it.

### 7.5. Presence

Presence tells the server what the client shows: the pane with the focus,
the panes on the screen, the size, and if the client is active. The server
uses it to size panes and to pick the panes to send. A Presence with a
higher `seq` replaces one with a lower `seq`.

## 8. Graphics

The server takes kitty graphics out of the pane output. In the output, an
ImageRef frame takes the place of the image. The image bytes go on their own
graphics stream: ImageBegin, then ImageChunk frames.

- `ImageBegin.hash` and `ImageRef.hash` are the SHA-256 of the image bytes.
- An ImageRef frame goes on the pane output stream, between PaneOutput
  frames. `ImageRef.seq` is the output offset where the image goes: the
  offset after the bytes of the frames before it. An ImageRef takes no bytes
  of the output, so the bytes after it continue at the same offset. Several
  ImageRef frames can have the same offset; they keep their order.
- `ImageRef.keys` is the control data of the kitty graphics transmission
  that the image replaces, without the payload and the `m` key. The client
  puts the image back at its offset as that transmission, so the terminal of
  the client gets the same command. Unicode placeholders (`U=1`) are
  text in the output and need nothing more.
- A server takes out only a direct transmission (`t=d`, the default) with
  action `t` or `T`. A server MAY leave any image in the output, for
  example a small one, or one that it has no room to hold.
- The server keeps an image while its ImageRef is in the output that it
  holds for a resume. A resumed stream sends the ImageRef frames from the
  resume offset again. A client MUST NOT place an image again that it has
  placed.
- For each ImageRef, the server sends the image bytes on a graphics stream
  if the client does not hold them. The client sends ImageHave on that
  graphics stream when it keeps the image, and the server then sends only
  the ImageRef for that hash. A client MUST keep an image that it named in
  ImageHave for the rest of the session.
- A client holds the output after an ImageRef until it has the image bytes.
  After a lost connection, a client resumes the output from the offset of
  the first image that it still waits for, so the server sends that image
  again.
- An image with `preview` set is a small version. The full version follows
  with another hash.
- With caps bit 3 in Hello and in Welcome, the server MAY send the bytes of
  an `rgb` or `rgba` image compressed with deflate (RFC 1951). `ImageBegin.encoding` is
  then `deflate`, `size` is the compressed size, and `raw_size` is the size
  of the image. The hash is the hash of the image, not of the compressed
  bytes. A server never sends an encoding to a client that did not set the
  bit, and a PNG image always goes as it is.

## 9. Transfers

A file transfer uses one transfer stream.

1. The sender sends TransferOffer.
2. The receiver sends TransferAccept. `offset` above 0 continues a transfer
   that stopped. `refuse` refuses it.
3. The sender sends TransferChunk frames from that offset.
4. The sender sends TransferEnd with the SHA-256 of the file. The receiver
   MUST compare it with the hash of the bytes that it wrote.
5. The receiver answers with TransferEnd. `ok` is true when it wrote the
   file. Then each side closes its side of the stream. The receiver waits
   for the sender to close its side before it closes the connection, so the
   last TransferEnd arrives.

A sender SHOULD put the SHA-256 of the file in `TransferOffer.hash`, or a
key in `TransferOffer.key`. With either, a receiver can continue a transfer
after a lost link. The rules below name both "the name of the offer". The
hash comes first when an offer has both.

- The receiver keeps the bytes of a transfer that stopped at a lost link,
  under the name of the offer. The Go module keeps them in
  `.NAME.tuios-trp-HASH.RAND.part` beside the target. HASH is the first 8
  bytes of the name of the offer in hex. RAND is a random suffix.
- Other users can write in some target folders. A receiver MUST NOT write
  through a link at a kept-bytes name. The Go module uses a kept file only
  when it is a regular file of the user with one link. It opens the file
  without following a symbolic link. It makes a new file with `O_EXCL`.
- When a later offer has the same name, the receiver accepts at `offset`, the
  count of bytes that it kept. The sender sends from that offset.
- When the target already holds a file with the size and the hash of the
  offer, the receiver accepts at `offset` equal to `size`. The sender then
  sends no TransferChunk, only TransferEnd.
- The receiver compares the hash of the whole file at the end, the kept
  bytes too. When it does not match, the receiver removes the kept bytes and
  ends with `ok` false. A sender that started above 0 then starts again at
  0.
- `offset` MUST NOT be more than `size`.

A key lets the sender send the first byte before it reads the whole file. The
sender computes the SHA-256 while it sends, and puts it in its TransferEnd.
The key is 32 bytes. The Go module makes it from the size, the modification
time, and the first and last MiB of the file. A key does not prove the
bytes: kept bytes that do not match cost a new start at 0, by the rule above.
With a key and no hash:

- When the receiver keeps no bytes for the key and the target has the size
  of the offer, the receiver accepts at `offset` equal to `size` and puts
  the SHA-256 of the target in `TransferAccept.hash`.
- The sender compares that hash with its own. When they match, it sends only
  TransferEnd. When they differ, it sends TransferChunk frames from 0, and
  the receiver writes them as a new file.
- A receiver that does not know `key` sees an offer with no hash. It accepts
  at 0 and checks the hash in TransferEnd.

### 9.1. Forwards

A client reaches a TCP port on the loopback of the server with one forward
stream for each connection.

1. The client opens a forward stream. `StreamOpen.transfer` holds a forward
   id that is unique in the session.
2. The client sends ForwardOpen with the port.
3. The server connects to the port on 127.0.0.1, then on ::1. When it has a
   connection, it sends an empty ForwardData. When it has none, or when it
   does not allow the forward, it sends Error and closes the stream.
4. Each side sends the bytes of the connection in ForwardData frames. When
   one side of the connection ends, that side closes its side of the stream,
   and the peer passes the half-close on.

A server MUST NOT connect to an address other than its own loopback for a
forward. A server SHOULD limit how many forwards one session holds open.

## 10. Flow control and heartbeat

- QUIC flow control, or the windows of the TCP carrier, limit the memory of
  the receiver.
- Graphics, transfer and forward streams are the bulk lane. A sender SHOULD
  send bulk data at a rate below the measured rate of the link, so that a
  queue does not delay keys and screen updates. The Go module paces the lane
  with a delay-based controller in the style of LEDBAT (RFC 6817). On the
  TCP carrier, the bulk lane also yields to the other streams.
- A busy CPU makes the link look slow. A sender SHOULD NOT lower its
  measure of the link rate from a round in which it did not send what its
  pacer allowed. It SHOULD NOT count a queue from a round trip sample that
  did not change since its last read.
- Control, events, pane output and input are never paced.
- Each peer sends Ping on the control stream every 15 seconds. The other peer
  answers with Pong, with the body of the Ping unchanged. Any frame from the
  peer shows that the link works. After two intervals with no frame from the
  peer, a peer counts the link as dead. A client then opens a new connection
  and resumes (section 7.2).

## 11. Errors

A peer closes the connection with a code. On QUIC, the code is the
application error code. On TCP, it is the code of the close record. An Error
frame ends one stream, with the same codes. `message` is one line for a
log.

| Code | Name | Meaning |
|---|---|---|
| 0 | OK | No error. A normal close |
| 1 | PROTOCOL | A frame is malformed or out of order, or the family is not known |
| 2 | NOT_AUTHORIZED | The server accepted none of the keys of the client |
| 3 | TIMEOUT | The peer did not complete the session setup in time |
| 4 | NOT_ALLOWED | The request is not allowed |

## 12. Versions and changes

- The ALPN value names the version: `tuios/1`. A change that an old peer
  cannot read gets a new ALPN value, such as `tuios/2`. A server can offer
  more than one version for a time.
- Inside version 1:
  - A new field gets a new number. A field number is never used again.
  - The type of a field does not change.
  - A new frame type is safe to skip.
  - A new feature that changes behaviour needs a bit in `caps` in Hello and
    Welcome.

## 13. Conformance

### 13.1. Test vectors

`trp/testdata/vectors/index.json` lists the vectors. Each vector is a pair
of files: `NAME.bin` with the input bytes and `NAME.json` with the
expected result. The JSON file has these fields:

| Field | Meaning |
|---|---|
| `kind` | `message`, `decode`, `reject` or `frames` |
| `name` | The name of the vector |
| `message` | The schema name of the message, for all kinds except `frames` |
| `input`, `input_hex` | The input file, and the same bytes in hex |
| `canonical_hex` | The canonical bytes of the message |
| `value` | The message in the proto3 JSON mapping, with schema field names |
| `frames` | The frames in the input, for `frames` |
| `error` | Why the input is malformed, for `reject` and some `frames` vectors |
| `note` | What the vector checks |

The kinds:

- `message`: canonical bytes. An SDK MUST decode them, and encode the
  result to the same bytes. It MUST decode them to `value`, and encode
  `value` to the same bytes.
- `decode`: valid bytes that are not canonical. An SDK MUST decode them and
  encode `canonical_hex`.
- `reject`: malformed bytes. An SDK MUST refuse them. The error text is
  free.
- `frames`: a byte stream. An SDK MUST split it into `frames`, or refuse
  it when `error` is set.

### 13.2. The adapter protocol

An SDK takes part in the suite with an adapter: a program that reads
requests on its standard input and writes answers on its standard output.
Each request and each answer is one JSON object on one line. The adapter
answers each request before it reads the next. It stops at the end of its
input.

Every answer has the `id` of its request. An answer with `error` set
refuses the request.

| Request | Answer |
|---|---|
| `{"id":1,"op":"hello"}` | `{"id":1,"name":"SDK name","ops":["roundtrip","decode","encode","frames"]}` |
| `{"id":2,"op":"roundtrip","message":"Ping","hex":"0801"}` | `{"id":2,"hex":"0801"}`: decode, then encode |
| `{"id":3,"op":"decode","message":"Ping","hex":"0801"}` | `{"id":3,"value":{"seq":"1"}}`: the proto3 JSON value |
| `{"id":4,"op":"encode","message":"Ping","value":{"seq":"1"}}` | `{"id":4,"hex":"0801"}` |
| `{"id":5,"op":"frames","hex":"0300"}` | `{"id":5,"frames":[{"type":3,"body_hex":""}]}` |

`ops` in the hello answer lists the ops that the adapter serves. The runner
skips the checks of other ops and counts them. An SDK conforms when it
serves every op and no check fails.

### 13.3. Run the suite

```sh
cd trp
go run ./cmd/trpconform -- ADAPTER-COMMAND [ARGS...]
go run ./cmd/trpconform -- go run ./cmd/trpconform -adapter   # the Go codec
PYTHONPATH=sdk/python go run ./cmd/trpconform -- python3 -m tuios_trp.conform   # the Python SDK
(cd sdk/rust && cargo build --bin trp-conform) && go run ./cmd/trpconform -- sdk/rust/target/debug/trp-conform   # the Rust SDK
```

The runner prints each failed check and a summary line. It exits 0 when every
check passes, 1 when a check fails, and 2 when it cannot run the adapter.

## 14. Security considerations

- TLS 1.3 protects every connection. The client checks the key of the server
  against its pin. It does not use a certificate authority.
- An SSH key proof signs a value from the TLS session. A proof from one
  connection does not work on another connection.
- 0-RTT data can be replayed. Section 5.4 limits it to verbs that only read
  and show no session data.
- A resume token works only with the key or the agent token that got it,
  and only after the client proves that key or gives that agent token again.
- An agent token is a bearer secret. It is safe only on a connection with a
  checked pin. The server keeps a hash, compares it in constant time, and
  refuses a token with no scope (section 5.3.1).
- A receiver limits frames to 1 MiB and checks every length before it reads
  the bytes.
- A server limits what one key can hold: sessions, verbs at the same time,
  connections to the daemon, attaches and the memory of the attaches. In
  tuios, the `daemon.trp_*` options set these limits.
- A relay sees node ids, IP addresses, packet sizes and timing. It cannot
  read or change QUIC packets. It can drop them, delay them, and replay
  0-RTT data, which section 5.4 limits. The early list of section 5.4
  MUST stay read-only for this reason.
- A peer sends its direct addresses only inside the connection, after
  Welcome.
- Punch packets carry a MAC from a key that only the two peers know, so a
  relay or another host cannot steer a peer to an address.
- This protocol is experimental. It has had no outside security review.
  Default host links of tuios stay on SSH until that review is done.

## 15. References

- RFC 2119, RFC 8174: key words for requirement levels.
- RFC 4648: base32.
- RFC 8446: TLS 1.3.
- RFC 8489: STUN.
- RFC 9000: QUIC.
- RFC 9221: unreliable datagrams in QUIC.
- The protobuf wire format: protobuf.dev/programming-guides/encoding.
- The proto3 JSON mapping: protobuf.dev/programming-guides/json.
- The sshsig format: PROTOCOL.sshsig in OpenSSH.
