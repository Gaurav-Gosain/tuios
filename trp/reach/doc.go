// Package reach carries QUIC packets between TRP peers that cannot reach
// each other directly. PathConn is a net.PacketConn that quic-go runs on in
// place of a UDP socket. It names each peer by its node id (NodeAddr) and
// sends each packet on a path that works. This version has one kind of path:
// a relay of tuios.dev/trp/relay. A server homes on its relays, and a client
// sends to the server through them with a ticket that the server signed.
//
// QUIC does not see the relay. The TLS pin check, the SSH key proof and
// every TRP frame are the same as on a direct path.
package reach
