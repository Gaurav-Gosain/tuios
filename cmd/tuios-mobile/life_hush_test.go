package main

import (
	"encoding/binary"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestLifeHush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLifeLink(t, nil)
		defer l.finish()
		p := l.open()
		first := l.wire(1)
		l.receipt("initial", p, first)
		installed := p.ps
		if installed == nil || first.reading.Load() != 1 {
			t.Fatal("the original stream is not reading")
		}
		l.b.Hold(true)
		time.Sleep(time.Second)
		l.b.SetAway(true)
		time.Sleep(pauseAfter - 100*time.Millisecond)
		synctest.Wait()
		p.Send([]byte("seen"))
		synctest.Wait()
		frame := binary.BigEndian.AppendUint32([]byte{dc.PaneFrameOutput}, 9)
		frame = binary.BigEndian.AppendUint64(frame, 1)
		if _, err := first.peer.Write(append(frame, 'x')); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if p.heard != 4 {
			t.Fatalf("heard prefix=%d, want 4", p.heard)
		}
		for _, b := range []string{"A", "B"} {
			p.Send([]byte(b))
			synctest.Wait()
		}
		l.receipt("before hush", p, first)
		p.mu.Lock()
		unheard, writing, sending := string(p.recent[p.heard:]), p.writing, p.sending
		p.mu.Unlock()
		if string(first.input) != "seenAB" || unheard != "AB" || writing != 0 || sending {
			t.Fatal("expected two unconfirmed bytes and an idle writer")
		}
		time.Sleep(100 * time.Millisecond)
		l.receipt("after hush", p, first)
		first.checkClosed(t)
		if !l.b.isQuiet() || l.b.paused || p.ps != nil || len(l.b.panes) != 1 || !p.resting {
			t.Error("background hush did not detach the published stream")
		}
		if !slices.Equal(first.leases, [][2]int{{80, 24}, {0, 0}}) {
			t.Errorf("renewal and release=%v", first.leases)
		}
		check := func(want string) {
			t.Helper()
			synctest.Wait()
			waiting, late := p.Unsent()
			if waiting != 0 || late != len(want) || string(p.late) != want || len(p.held) != 0 {
				t.Errorf("held=%q decision=%q, want only %q for a decision", p.held, p.late, want)
			}
		}
		check("AB")
		p.Send([]byte("C"))
		check("ABC")
		time.Sleep(2*leaseRenew + time.Millisecond)
		l.receipt("still quiet", p, first)
		if len(l.streams) != 1 || first.reading.Load() != 0 || len(first.leases) != 2 || string(first.input) != "seenAB" {
			t.Error("old reader, input, lease or reconnect survived hush")
		}
		l.b.SetAway(false)
		second := l.wire(2)
		l.receipt("foreground", p, second)
		if l.b.isQuiet() || p.ps == nil || p.ps == installed || second.reading.Load() != 1 || len(second.input) != 0 {
			t.Fatal("foreground did not open a fresh stream without automatic replay")
		}
		check("ABC")
		p.Send([]byte("D"))
		check("ABCD")
		l.receipt("before explicit recovery", p, second)
		if len(second.input) != 0 {
			t.Error("input replayed before the explicit decision")
		}
		p.SendUnsent()
		synctest.Wait()
		p.SendUnsent()
		check("")
		time.Sleep(2*leaseRenew + time.Millisecond)
		l.receipt("old peer after reopen", p, first)
		l.receipt("reopened", p, second)
		if string(first.input) != "seenAB" || string(second.input) != "ABCD" {
			t.Errorf("input before=%q after=%q, want seenAB then ABCD", first.input, second.input)
		}
		if len(l.streams) != 2 || len(l.b.panes) != 1 || first.reading.Load() != 0 || second.reading.Load() != 1 || second.eof.Load() != 0 || second.closes.Load() != 0 || len(first.leases) != 2 || !slices.Equal(second.leases, [][2]int{{80, 24}, {80, 24}}) {
			t.Error("expected one active reader and one renewal per tick on reopen")
		}
		if first.closes.Load() != 1 || first.eof.Load() != 1 {
			t.Errorf("old stream after reopen has Close calls=%d and peer EOF=%d", first.closes.Load(), first.eof.Load())
		}
	})
}

func TestLifePublishedClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLifeLink(t, nil)
		defer l.finish()
		p := l.open()
		w := l.wire(1)
		if p.ps == nil || w.reading.Load() != 1 {
			t.Fatal("stream was not published")
		}
		p.Fit(0, 0)
		p.Term().Trim()
		time.Sleep(2 * time.Second)
		p.Close()
		time.Sleep(2*leaseRenew + time.Millisecond)
		l.receipt("published close", p, w)
		w.checkClosed(t)
		if p.ps != nil || len(l.b.panes) != 0 || len(l.streams) != 1 || !slices.Equal(w.leases, [][2]int{{0, 0}}) {
			t.Error("reader or renewal survived last-view cleanup")
		}
	})
}
