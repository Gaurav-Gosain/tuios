package federation

import (
	"context"
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

type silentResumer struct {
	*fakeResumer
}

func (*silentResumer) OpenStream(ctx context.Context, _ StreamOpen) (io.ReadWriteCloser, error) {
	c, peer := net.Pipe()
	go func() {
		defer peer.Close()
		_, _ = io.Copy(io.Discard, peer)
	}()
	return c, nil
}

// A cut just after a heartbeat leaves a new reader waiting for hello.
// Two unanswered pings already span the quiet period when we reconnect.
func TestSilentHostReportedBeforeHandshakeTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		l := newLink(Host{Name: "far"}, Options{}.withDefaults())
		l.set(StatusUp, "", "")
		f := &silentResumer{&fakeResumer{done: make(chan struct{})}}
		go l.heartbeat(ctx, streamLinks{StreamLink: f}, nil, func() { t.Error("the session closed") }, newSleepWatch().slept)
		time.Sleep(DefaultHeartbeat + DefaultHeartbeatTimeout)
		synctest.Wait()
		if f.reconnects.Load() != 0 || l.report().Status != StatusUp {
			t.Fatal("one missed ping took the host offline")
		}
		time.Sleep(heartbeatRetry + DefaultHeartbeatTimeout)
		synctest.Wait()
		if f.reconnects.Load() != 1 {
			t.Fatal("the second missed ping did not start a reconnect")
		}
		if got := l.report().Status; got != StatusReconnecting {
			t.Fatalf("after two unanswered pings the host is %s while it reconnects", got)
		}
	})
}
