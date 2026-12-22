package transport

import (
	"context"
	"net"
	"testing"
	"time"
)

// TestStreamsWaitForASlowAccept: a peer opens a stream for each of many panes
// before the other side takes the first one, as a server does for a client
// that is busy. Every stream must wait and work, up to MaxStreams.
func TestStreamsWaitForASlowAccept(t *testing.T) {
	near, far := net.Pipe()
	defer func() { _ = near.Close(); _ = far.Close() }()
	c, s := newMuxConn(near, nil, true), newMuxConn(far, nil, false)
	s.admitted.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := range MaxStreams {
		st, err := c.OpenStream(ctx)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		if _, err := st.Write([]byte{byte(i)}); err != nil {
			t.Fatalf("write on stream %d: %v", i, err)
		}
	}
	for i := range MaxStreams {
		st, err := s.AcceptStream(ctx)
		if err != nil {
			t.Fatalf("the peer took %d of %d streams: %v", i, MaxStreams, err)
		}
		b := make([]byte, 1)
		if _, err := st.Read(b); err != nil || b[0] != byte(i) {
			t.Fatalf("stream %d read %d, %v", i, b[0], err)
		}
	}
}
