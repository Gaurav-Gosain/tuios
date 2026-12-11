//go:build !linux

package transport

import "net"

func tuneTCP(net.Conn) {}
