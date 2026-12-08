// Package trp is the tuios remote protocol (TRP): the wire format, the codec,
// the framing and the transport that a tuios client and a tuios server use
// across a network.
//
// TRP is a draft and experimental. The specification is docs/protocol/TRP.md
// in the tuios repository. The schema is proto/tuios.proto.
//
// The module holds these packages:
//
//   - frame: the frame layer. A frame is a varint type, a varint length and a
//     body. Every TRP stream and datagram carries frames.
//   - msg: the messages of proto/tuios.proto, with a codec that trpgen
//     generates.
//   - wire: the runtime of the generated codec.
//   - cmd/trpgen: the generator. It reads a proto3 file and writes a Go codec
//     with no reflection.
//   - conform and cmd/trpconform: the conformance suite runner, for the test
//     vectors in testdata/vectors.
//   - relay: the relay protocol, a server that passes packets between peers
//     by node id, and its client.
//   - reach: a net.PacketConn over relays, which QUIC runs on to reach a
//     peer by its node id.
package trp
