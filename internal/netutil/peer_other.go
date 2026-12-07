//go:build !linux

package netutil

import "net"

// PeerIsUs reports whether the peer of a loopback connection runs as this
// user. Only Linux can tell, so it is true here.
func PeerIsUs(net.Conn) bool { return true }
