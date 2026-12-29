package trpclient

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/trplink"
	"tuios.dev/trp/transport"
)

type stuckStream struct {
	transport.Stream
	mu      sync.Mutex
	wdl     time.Time
	wake    chan struct{}
	writing chan struct{}
	closed  bool
}

func (s *stuckStream) SetWriteDeadline(t time.Time) error {
	s.mu.Lock()
	s.wdl = t
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

func (s *stuckStream) Write(p []byte) (int, error) {
	select {
	case s.writing <- struct{}{}:
	default:
	}
	for {
		s.mu.Lock()
		dl := s.wdl
		s.mu.Unlock()
		if dl.IsZero() {
			<-s.wake
			continue
		}
		if !time.Now().Before(dl) {
			return 0, os.ErrDeadlineExceeded
		}
		t := time.NewTimer(time.Until(dl))
		select {
		case <-s.wake:
		case <-t.C:
		}
		t.Stop()
	}
}

func (s *stuckStream) Close() error {
	s.closed = true
	return nil
}

func (s *stuckStream) CloseWrite() error { return nil }

// TestDetachEndsWhenThePeerStopsReading: a write stuck on a peer that reads
// nothing must not keep detach, and so Client.Close, past its deadline.
func TestDetachEndsWhenThePeerStopsReading(t *testing.T) {
	st := &stuckStream{wake: make(chan struct{}, 1), writing: make(chan struct{}, 1)}
	ds := &detachStream{Stream: st}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := &bridge{c: &Client{ctx: ctx}, out: trplink.NewOutbox(1 << 20), attachSt: ds, attachEnd: make(chan struct{})}
	wrote := make(chan error, 1)
	go func() {
		_, err := ds.Write([]byte("a frame the peer never reads"))
		wrote <- err
	}()
	<-st.writing
	start := time.Now()
	done := make(chan struct{})
	go func() {
		b.detach(start, start.Add(200*time.Millisecond))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("detach still waits 5s after its 200ms deadline")
	}
	if !st.closed {
		t.Error("The stream still accepts reads after the detach deadline.")
	}
	if err := <-wrote; err == nil {
		t.Fatal("the stuck write reported success")
	}
	if _, err := ds.Write([]byte("after the close")); !errors.Is(err, errDetached) {
		t.Fatalf("a write after CloseWrite returned %v, want errDetached", err)
	}
}
