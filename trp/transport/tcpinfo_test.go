//go:build linux || darwin

package transport

import (
	"net"
	"testing"
	"time"
)

// TestLookTCPSeesABareAcknowledgement writes to a peer that never answers. Its
// kernel still acknowledges the bytes, and the probe must see that as life.
func TestLookTCPSeesABareAcknowledgement(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	nc, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	rc, err := nc.(*net.TCPConn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var mark, put uint64
	look := func() (l tcpLook) {
		_ = rc.Control(func(fd uintptr) { l = lookTCP(int(fd), &mark, put, 0) })
		return l
	}
	look()
	if l := look(); !l.ok || l.heard {
		t.Fatalf("a connection at rest gives %+v", l)
	}
	n, err := nc.Write(make([]byte, 1000))
	if err != nil {
		t.Fatal(err)
	}
	put = uint64(n)
	heard := false
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for end := time.After(5 * time.Second); ; {
		got := look()
		heard = heard || got.heard
		if heard && got.acked >= put && got.acked <= put+1 {
			return
		}
		select {
		case <-tick.C:
		case <-end:
			t.Fatalf("the acknowledgement of %d bytes never showed: heard %t, %+v", put, heard, got)
		}
	}
}
