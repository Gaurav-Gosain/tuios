// Package transport carries the tuios remote protocol (TRP) between a client
// and a server.
//
// It offers one connection API over two carriers. The first is QUIC (RFC 9000)
// with ALPN "tuios/1", TLS 1.3, QUIC datagrams and 0-RTT. The second is TLS 1.3
// over TCP, with a small stream multiplexer on top, for networks that block
// UDP. A Dialer races the two: it starts QUIC, starts TCP 250 ms later unless
// QUIC is up, keeps the winner, and remembers a failed QUIC attempt per host for
// a minute. The time grows with each failure in a row, up to 24 hours.
//
// The server proves its identity with a pinned key and no certificate
// authority: the client knows the SHA-256 of the server's public key (a Pin)
// and refuses any other key. Client identity is not part of this package; the
// session layer proves an SSH key over the TLS exporter of a Conn.
//
// Above this package, code sees streams and datagrams and does not know which
// carrier it runs on, except through Conn.Kind and Conn.NativeDatagrams.
//
// # Server key check
//
// The client turns off the WebPKI chain check and checks the pin in its
// place, in tls.Config.VerifyConnection. That runs on full and on resumed
// handshakes. TLS still checks the server's CertificateVerify signature, so
// only the holder of the pinned private key can complete a handshake.
//
// # TCP carrier wire format
//
// The TCP carrier sends frames on one TLS stream. Each frame is a 9 byte
// header and a payload:
//
//	byte 0     frame type
//	bytes 1-4  stream id, big endian (0 for the connection)
//	bytes 5-8  payload length, big endian, at most 64 KiB
//
// Frame types: 1 open, 2 data, 3 fin (no more data from the sender), 4 reset
// (abort both directions), 5 window (8 byte absolute receive limit, for a
// stream or for the connection on stream 0), 6 datagram (stream 0), 7 close
// (8 byte code and a reason, stream 0), 8 stop (the receiver reads no more),
// 9 ping and 10 pong (an 8 byte sequence number, stream 0). While data flows,
// each side sends a ping every 200 ms. While bulk data flows, it sends the
// next ping when the pong comes back, if the round trip was at least 5 ms.
// So Conn.RTT includes the queue in the kernel send buffer and on the path.
// The client opens odd stream ids and the server even ones, each in rising
// order. Both ends start with a 1 MiB window per stream and 16 MiB per
// connection, as QUIC does, so a reader that stops reading one stream cannot
// stall the others. Any frame that breaks these rules closes the connection.
// Data frames are at most 16 KiB, so a frame of an urgent stream overtakes
// bulk data quickly.
//
// # Silence on the TCP carrier
//
// After a write, the client expects the pong of a ping that it sent later. It
// watches the connection until that pong, and tells on Silent.Silence when
// nothing arrived for SilentAfter. An idle connection has no watch and no timer.
//
// During a slow upload the ping waits behind the data, so a late pong alone is
// no silence. While the kernel still holds the ping, each segment from the peer
// counts as life. Linux, macOS and FreeBSD tell this. A connection of another
// system, or of a network in user space, does not. Then the client waits longer:
// one second more for each 4 KiB that has no answer. It does so too after the
// next hop took the ping, because that hop may be a proxy with a slow line.
package transport
