package main

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestLifeLateReply(t *testing.T) {
	for _, mode := range []string{"last_view", "direct_close_with_fit"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				l := newLifeLink(t, gate)
				defer l.finish()
				old := l.open()
				first := l.wire(1)
				l.receipt("old request gated", old, first)
				if first.replied || old.ps != nil || len(l.b.panes) != 1 {
					t.Fatal("the first open did not wait for its reply")
				}
				cancelled := false
				cancel := old.cancel
				old.cancel = func() { cancel(); cancelled = true }
				if mode == "last_view" {
					old.Fit(0, 0)
					old.Term().Trim()
					time.Sleep(2 * time.Second)
					synctest.Wait()
				}
				if waiting, late := old.Unsent(); waiting+late != 0 {
					t.Fatal("unsent input prevents last-view cleanup")
				}
				old.Close()
				l.receipt("old closed", old, first)
				if !cancelled || len(l.b.panes) != 0 || old.ps != nil || first.replied {
					t.Fatal("the pending pane did not cancel and unregister")
				}
				t.Logf("cancel called=%t remaining panes=%d", cancelled, len(l.b.panes))
				next := l.open()
				second := l.wire(2)
				l.receipt("replacement before release", next, second)
				installed := next.ps
				if next == old || installed == nil || !second.replied || second.reading.Load() != 1 {
					t.Fatal("the replacement is not reading")
				}
				close(gate)
				l.receipt("old after release", old, first)
				if !first.replied {
					t.Fatal("the successful reply did not reach the client")
				}
				if old.ps != nil || first.frameReads.Load() != 0 {
					t.Error("the retired pane published a stream or began a frame read")
				}
				if len(old.kick) != 0 {
					t.Fatal("the retired pane already has a pending kick")
				}
				old.kick <- struct{}{}
				synctest.Wait()
				t.Logf("retired renewal loop consumed kick=%t", len(old.kick) == 0)
				if len(old.kick) == 0 {
					t.Error("the retired stream consumed a renewal-loop kick")
				}
				time.Sleep(2*leaseRenew + time.Millisecond)
				l.receipt("old after two ticks", old, first)
				first.checkClosed(t)
				if len(first.leases) != 0 {
					t.Errorf("retired stream wrote leases %v", first.leases)
				}
				l.receipt("replacement after two ticks", next, second)
				if _, ok := l.b.panes[next]; !ok || len(l.b.panes) != 1 || len(l.streams) != 2 || next.ps != installed || second.reading.Load() != 1 || second.closes.Load() != 0 || second.eof.Load() != 0 || !slices.Equal(second.leases, [][2]int{{80, 24}, {80, 24}}) {
					t.Error("replacement registration, stream, reader or renewals changed")
				}
				if live := first.reading.Load() + second.reading.Load(); live != 1 {
					t.Errorf("active readers on this route=%d, want 1", live)
				}
				if first.reading.Load() != 0 {
					_ = first.peer.Close()
					l.receipt("old after forced peer cleanup", old, first)
					if old.ps != nil || first.reading.Load() != 0 || next.ps != installed || second.reading.Load() != 1 {
						t.Error("forced cleanup failed or displaced the replacement")
					}
				}
			})
		})
	}
}
