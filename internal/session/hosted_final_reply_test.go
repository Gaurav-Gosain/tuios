package session

import (
	"context"
	"net"
	"testing"
	"time"
)

type lastReplyConn struct {
	net.Conn
	channel *hostedCallChannel
}

func (c *lastReplyConn) SetWriteDeadline(time.Time) error { return nil }
func (c *lastReplyConn) Write(p []byte) (int, error) {
	c.channel.pending[1] <- hostedCallReply{ID: 1, Result: []byte("42")}
	close(c.channel.done)
	return len(p), nil
}
func TestHostedReplySurvivesImmediateDisconnect(t *testing.T) {
	for range 64 {
		sink := new(lastReplyConn)
		sink.channel = newHostedCallChannel(sink)
		result, err := sink.channel.call(context.Background(), "list-windows", nil)
		if err != nil || string(result) != "42" {
			t.Fatalf("lost a completed response: %q %v", result, err)
		}
	}
}
