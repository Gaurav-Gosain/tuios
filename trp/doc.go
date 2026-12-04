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
package trp
