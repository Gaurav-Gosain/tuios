// Package reach carries QUIC packets between TRP peers that cannot reach
// each other by address. PathConn is a net.PacketConn that quic-go runs on in
// place of a UDP socket. It names each peer by its node id (NodeAddr) and
// sends each packet on a path that works: a relay of tuios.dev/trp/relay, or a
// direct UDP path. A server homes on its relays, and a client sends to the
// server through them. A Meeting then looks for a direct path under the same
// QUIC connection, and the relay stays as the way back.
//
// QUIC does not see the path. The TLS pin check, the SSH key proof and
// every TRP frame are the same as on a direct path.
package reach
