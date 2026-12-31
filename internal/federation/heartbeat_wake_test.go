package federation

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestWakeDoesNotDropTheNewConnectionAfterAStalePing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		l := newLink(Host{Name: "mac"}, Options{Heartbeat: DefaultHeartbeat, HeartbeatTimeout: DefaultHeartbeatTimeout})
		f := &fakeResumer{done: make(chan struct{})}
		f.refuse.Store(true)
		woke := true
		slept := func() bool {
			first := woke
			woke = false
			return first
		}
		go l.heartbeat(ctx, streamLinks{StreamLink: f}, nil, func() { t.Error("the session closed") }, slept)
		time.Sleep(DefaultHeartbeat)
		synctest.Wait()
		if n := f.reconnects.Load(); n != 1 {
			t.Errorf("one wake and a failed ping requested %d reconnects, want 1", n)
		}
		time.Sleep(2 * heartbeatRetry)
		synctest.Wait()
		if n := f.reconnects.Load(); n != 2 {
			t.Errorf("two further failed pings brought the reconnect count to %d, want 2", n)
		}
	})
}

func TestSleepJumpKeepsAnAnsweringConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		l := newLink(Host{Name: "far"}, Options{}.withDefaults())
		f := &countedProbeLink{silentResumer: silentResumer{&fakeResumer{done: make(chan struct{})}}}
		f.reply.Store(true)
		go l.heartbeat(ctx, streamLinks{StreamLink: f}, nil, func() { t.Error("ended a live session") }, func() bool { return true })
		time.Sleep(DefaultHeartbeat + 3*time.Second)
		synctest.Wait()
		if len(f.starts) != 1 || f.reconnects.Load() != 0 {
			t.Errorf("pings %d, reconnects %d", len(f.starts), f.reconnects.Load())
		}
	})
}
