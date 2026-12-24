package transport

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"
)

// TestStreamsOpenedTogetherKeepTheConnection: many goroutines open a stream at
// the same moment, as a client with many panes does after a reconnect. The
// peer must take all of them, and the connection must stay up.
func TestStreamsOpenedTogetherKeepTheConnection(t *testing.T) {
	const opens = 60
	for range 20 {
		near, far := net.Pipe()
		c, s := newMuxConn(near, nil, true), newMuxConn(far, nil, false)
		s.admitted.Store(true)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range opens {
			wg.Go(func() {
				<-start
				if _, err := c.OpenStream(ctx); err != nil {
					t.Errorf("open: %v", err)
				}
			})
		}
		close(start)
		for i := range opens {
			if _, err := s.AcceptStream(ctx); err != nil {
				t.Errorf("the peer took %d of %d streams: %v", i, opens, err)
				break
			}
		}
		_ = near.Close()
		_ = far.Close()
		wg.Wait()
		cancel()
		if t.Failed() {
			return
		}
	}
}
