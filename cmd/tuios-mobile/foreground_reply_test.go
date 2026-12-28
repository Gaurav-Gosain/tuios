package main

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestForegroundBeforeOpenReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		l := pendingFixture(t, gate)
		defer l.finish()
		l.release()
		l.b.Hold(true)
		l.b.SetAway(true)
		time.Sleep(time.Second)
		p := l.open()
		old := l.wire(1)
		l.receipt("first open pending", p, old)
		if old.replied || p.ps != nil || l.b.isQuiet() {
			t.Fatal("the open did not start during the grace period")
		}
		time.Sleep(pauseAfter - time.Second)
		l.receipt("pause completed", p, old)
		if !l.b.isQuiet() || !p.resting || old.replied || p.ps != nil {
			t.Fatal("the pause did not retire the pending open")
		}
		time.Sleep(100 * time.Millisecond)
		l.b.SetAway(false)
		synctest.Wait()
		if l.b.isQuiet() || old.replied {
			t.Fatal("foreground did not precede the reply")
		}
		t.Logf("%v foreground before reply, opens=%d", time.Since(l.start), len(l.streams))
		time.Sleep(100 * time.Millisecond)
		close(gate)
		synctest.Wait()
		if !old.replied {
			t.Fatal("the successful old reply did not reach the client")
		}
		t.Logf("%v old reply, opens=%d pane stream=%t old reads=%d active=%d close=%d peerEOF=%d", time.Since(l.start), len(l.streams), p.ps != nil, old.frameReads.Load(), old.reading.Load(), old.closes.Load(), old.eof.Load())
		if old.frameReads.Load() != 0 || old.reading.Load() != 0 {
			t.Error("the obsolete open started a reader after foreground")
		}
		time.Sleep(2*leaseRenew + time.Millisecond)
		synctest.Wait()
		t.Logf("%v old stream, opens=%d frames=%q leases=%v at=%v read deadlines=%v write deadlines=%v", time.Since(l.start), len(l.streams), l.first.frames, old.leases, old.at, l.first.reads, l.first.writes)
		old.checkClosed(t)
		if len(l.first.frames) != 0 || len(old.leases) != 0 {
			t.Error("the obsolete stream sent frames after foreground")
		}
		if len(l.streams) != 2 {
			t.Fatalf("got %d opens, want exactly one fresh open after pause", len(l.streams))
		}
		fresh := l.wire(2)
		l.receipt("fresh reader", p, fresh)
		if p.ps == nil || len(l.b.panes) != 1 || fresh.reading.Load() != 1 || fresh.closes.Load() != 0 || fresh.eof.Load() != 0 || !slices.Equal(fresh.leases, [][2]int{{80, 24}, {80, 24}}) {
			t.Error("the new stream must be the sole reader and renew twice")
		}
	})
}
