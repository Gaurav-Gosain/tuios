package transport

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// TestACloseDuringAWriteKeepsTheConnection: a stream closes while a write on it
// waits for the wire. The end of the stream must go out after the data, or the
// peer closes the whole connection and every stream on it.
func TestACloseDuringAWriteKeepsTheConnection(t *testing.T) {
	for round := range 100 {
		near, far := net.Pipe()
		c, s := newMuxConn(near, nil, true), newMuxConn(far, nil, false)
		s.admitted.Store(true)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		st, err := c.OpenStream(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.AcceptStream(ctx); err != nil {
			t.Fatal(err)
		}
		c.wl.lock(true)
		var wg sync.WaitGroup
		wg.Go(func() { _, _ = st.Write([]byte("last words")) })
		time.Sleep(time.Millisecond)
		wg.Go(func() { _ = st.CloseWrite() })
		time.Sleep(time.Millisecond)
		c.wl.unlock()
		wg.Wait()
		if _, err = c.OpenStream(ctx); err == nil {
			_, err = s.AcceptStream(ctx)
		}
		_ = near.Close()
		_ = far.Close()
		cancel()
		if err != nil {
			t.Fatalf("round %d: a stream closed during a write and the connection ended: %v", round, err)
		}
	}
}

func TestMuxWriteCountsPayloadOnConnectionClose(t *testing.T) {
	near, far := net.Pipe()
	defer near.Close()
	s := newMuxStream(newMuxConn(near, nil, true), 1, true)
	var prefix [muxHeaderSize + 2]byte
	read := make(chan error, 1)
	go func() {
		_, err := io.ReadFull(far, prefix[:])
		_ = far.Close()
		read <- err
	}()

	n, err := s.Write([]byte("ABCD"))
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	if muxType(prefix[0]) != muxData || string(prefix[muxHeaderSize:]) != "AB" {
		t.Fatalf("unexpected frame prefix %x", prefix)
	}
	if n != 2 || err != io.ErrClosedPipe && !errors.Is(err, ErrDialRefused) {
		t.Fatalf("Write returned (%d, %v), want (2, %v)", n, err, io.ErrClosedPipe)
	}
}
