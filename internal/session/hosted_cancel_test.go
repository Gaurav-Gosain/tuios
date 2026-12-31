package session

import (
	"context"
	"net"
	"testing"
	"time"
)

type canceledCallSink struct {
	net.Conn
	writes int
}

func (c *canceledCallSink) SetWriteDeadline(time.Time) error { return nil }
func (c *canceledCallSink) Write(p []byte) (int, error)      { c.writes++; return len(p), nil }
func TestCanceledHostedCallDoesNotWrite(t *testing.T) {
	sink := new(canceledCallSink)
	c := newHostedCallChannel(sink)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.call(ctx, "send-keys", nil)
	if err == nil || sink.writes != 0 || len(c.pending) != 0 || c.inFlight != 0 {
		t.Fatalf("writes %d in flight %d error %v", sink.writes, c.inFlight, err)
	}
}
