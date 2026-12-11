package transport

import (
	"net"
	"syscall"
)

const (
	tcpThinLinearTimeouts = 16
	tcpRTOMaxMs           = 44
	tcpRTOMax             = 1000
)

func tuneTCP(nc net.Conn) {
	tc, ok := nc.(*net.TCPConn)
	if !ok {
		return
	}
	rc, err := tc.SyscallConn()
	if err != nil {
		return
	}
	_ = rc.Control(func(fd uintptr) {
		_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpThinLinearTimeouts, 1)
		_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpRTOMaxMs, tcpRTOMax)
	})
}
