package transport

import (
	"errors"
	"net"
	"syscall"
	"testing"
)

// TestTuneTCPCapsTheRetransmitTimeout checks that the TCP carrier asks the
// kernel for linear retries and a 1 s cap on the retransmission timeout, so
// the first retry after an outage is at most a second away.
func TestTuneTCPCapsTheRetransmitTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	nc, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	tuneTCP(nc)
	rc, err := nc.(*net.TCPConn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var linear, rtoMax int
	var linearErr, rtoErr error
	if err := rc.Control(func(fd uintptr) {
		linear, linearErr = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpThinLinearTimeouts)
		rtoMax, rtoErr = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpRTOMaxMs)
	}); err != nil {
		t.Fatal(err)
	}
	if linearErr != nil || linear != 1 {
		t.Fatalf("thin linear timeouts = %d, %v; want 1", linear, linearErr)
	}
	if errors.Is(rtoErr, syscall.ENOPROTOOPT) {
		t.Skip("this kernel has no TCP_RTO_MAX_MS")
	}
	if rtoErr != nil || rtoMax != tcpRTOMax {
		t.Fatalf("rto max = %d ms, %v; want %d", rtoMax, rtoErr, tcpRTOMax)
	}
}
