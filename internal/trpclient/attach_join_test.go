package trpclient

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/trp/transport"
)

type countConn struct {
	transport.Conn
	opened atomic.Int32
}

func (c *countConn) Context() context.Context { return context.Background() }

func (c *countConn) OpenStream(context.Context) (transport.Stream, error) {
	c.opened.Add(1)
	return nil, errors.New("no stream")
}

// TestAnAttachOpensOneStreamForEachConnection: an attach that starts while the
// client connects hears of the connection twice, from the client and from its
// own wait. It must open one stream. Its own wait can also end late, with a
// connection that the client has already replaced, and must not go back to it.
func TestAnAttachOpensOneStreamForEachConnection(t *testing.T) {
	b := newTestBridge(t)
	first, second := &countConn{}, &countConn{}
	b.connected(first)
	b.join(first, false)
	b.connected(second)
	b.join(first, false)
	time.Sleep(200 * time.Millisecond)
	if n, m := first.opened.Load(), second.opened.Load(); n != 1 || m != 1 {
		t.Fatalf("the attach opened %d and %d streams, want one on each connection", n, m)
	}
	if b.conn != second {
		t.Fatal("the attach went back to the old connection")
	}
}
