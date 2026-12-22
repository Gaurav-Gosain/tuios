package transport

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// TestAPongWithAFullControlQueueEndsTheConnection: the peer stops reading, so
// the control frames pile up, and then answers a ping. The answer asks for the
// next ping, which has no room, and that must close the connection.
func TestAPongWithAFullControlQueueEndsTheConnection(t *testing.T) {
	near, far := net.Pipe()
	defer func() { _ = near.Close(); _ = far.Close() }()
	m := newMuxConn(near, nil, true)
	m.ping()
	ping := make([]byte, muxHeaderSize+8)
	if _, err := io.ReadFull(far, ping); err != nil {
		t.Fatal(err)
	}
	m.queueControl(muxWindow, 0, make([]byte, 8))
	for deadline := time.Now().Add(10 * time.Second); len(m.control) > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the control loop took no frame")
		}
	}
	for range cap(m.control) {
		m.queueControl(muxWindow, 0, make([]byte, 8))
	}
	if m.Context().Err() != nil {
		t.Fatal("the connection ended before the pong, so this proves nothing")
	}
	m.bulkWrote.Store(true)
	time.Sleep(2 * muxPingFloor)
	ping[0] = byte(muxPong)
	if _, err := far.Write(ping); err != nil {
		t.Fatal(err)
	}
	select {
	case <-m.Context().Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the connection still hangs 10s after the pong")
	}
	if err := m.err(); !errors.Is(err, ErrMuxProtocol) {
		t.Fatalf("the connection ended with %v, want %v", err, ErrMuxProtocol)
	}
}
