// Package relay is the TRP relay protocol (trp-relay/1): a server that passes
// QUIC packets between TRP peers by node id, and the client that a peer uses
// to reach it.
//
// A peer opens TLS 1.3 to the relay and upgrades an HTTP request to
// tuios-relay/1. Its first frame is RelayHello, signed by its node key over
// the relay URL and the TLS exporter of the connection, so a proof works on
// one connection to one relay only. A server whose node id is in the relay's
// allow file can home there: the relay then routes packets for its node id
// to that connection. A client sends to a homed server only after it gives a
// ticket that the server signed for the client's node id.
//
// The relay cannot read or change the packets: they are QUIC packets that
// TLS protects end to end with the pin check of TRP. It sees node ids,
// addresses, sizes and timing, and its worst attack is to drop packets.
//
// The protocol is docs/protocol/TRP-RELAY.md in the tuios repository. It is
// a draft and experimental.
package relay
