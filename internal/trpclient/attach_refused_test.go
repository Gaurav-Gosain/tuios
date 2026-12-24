package trpclient

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"tuios.dev/trp/transport"
)

type resetStream struct{ transport.Stream }

func (resetStream) Write(p []byte) (int, error)      { return len(p), nil }
func (resetStream) Read([]byte) (int, error)         { return 0, transport.ErrStreamReset }
func (resetStream) SetReadDeadline(time.Time) error  { return nil }
func (resetStream) SetWriteDeadline(time.Time) error { return nil }

type resetConn struct {
	transport.Conn
	ctx context.Context
}

func (c resetConn) Context() context.Context { return c.ctx }

func (c resetConn) OpenStream(context.Context) (transport.Stream, error) { return resetStream{}, nil }

// TestAnAttachTheServerResetsEnds: a server that resets the attach stream on a
// connection that still works ends the attach. A reset that comes with the end
// of the connection does not, because the attach goes on on the next one.
func TestAnAttachTheServerResetsEnds(t *testing.T) {
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	b := newTestBridge(t)
	b.local, b.remote = net.Pipe()
	b.runAttach(resetConn{ctx: gone})
	if b.ended {
		t.Fatal("a lost connection ended the attach")
	}
	b.runAttach(resetConn{ctx: t.Context()})
	_ = b.local.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := b.local.Read(make([]byte, 1)); !b.ended || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the attach waits after the server reset its stream: %v", err)
	}
}
