package main

import (
	"context"
	"encoding/binary"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type pendingLink struct {
	*lifeLink
	first *pendingWire
	taken atomic.Bool
}

type pendingWire struct {
	net.Conn
	reads, writes []time.Duration
	frames        []byte
	closing       atomic.Int32
	unblock       chan struct{}
}

func (l *pendingLink) Open(ctx context.Context, options dc.OpenOptions) (net.Conn, error) {
	c, err := l.lifeLink.Open(ctx, options)
	if err != nil || !l.taken.CompareAndSwap(false, true) {
		return c, err
	}
	l.first.Conn = c
	return l.first, nil
}

func (w *pendingWire) SetReadDeadline(d time.Time) error {
	w.reads = append(w.reads, max(0, time.Until(d)))
	return w.Conn.SetReadDeadline(d)
}

func (w *pendingWire) SetWriteDeadline(d time.Time) error {
	w.writes = append(w.writes, max(0, time.Until(d)))
	return w.Conn.SetWriteDeadline(d)
}

func (w *pendingWire) Write(b []byte) (int, error) {
	if len(b) > 0 && b[0] != '{' {
		w.frames = append(w.frames, b[0])
	}
	return w.Conn.Write(b)
}

func (w *pendingWire) Close() error {
	w.closing.Add(1)
	<-w.unblock
	return w.Conn.Close()
}

func pendingFixture(t *testing.T, gate chan struct{}) *pendingLink {
	l := &pendingLink{lifeLink: newLifeLink(t, gate), first: &pendingWire{unblock: make(chan struct{})}}
	c := l.b.conns[0]
	c.t, c.r = l, dc.NewRemote(l, "test")
	return l
}

func (l *pendingLink) release() {
	select {
	case <-l.first.unblock:
	default:
		close(l.first.unblock)
	}
	synctest.Wait()
}

func (l *pendingLink) finish() {
	l.release()
	l.lifeLink.finish()
}

func (l *pendingLink) checkClosing(p *livePane) {
	l.t.Helper()
	synctest.Wait()
	w := l.first
	for name, mu := range map[string]*sync.Mutex{"backend": &l.b.mu, "pane": &p.mu} {
		if !mu.TryLock() {
			l.t.Fatalf("%s lock held in Close", name)
		}
		mu.Unlock()
	}
	l.t.Logf("blocked close calls=%d detached=%t locks free=true read deadlines=%v write deadlines=%v outbound frames=%q", w.closing.Load(), p.ps == nil, w.reads, w.writes, w.frames)
	if w.closing.Load() != 1 || p.ps != nil {
		l.t.Error("close must claim and detach the stream before transport shutdown")
	}
	if !slices.Equal(w.reads, []time.Duration{30 * time.Second, 10 * time.Second, 0}) || len(w.writes) < 3 || !slices.Equal(w.writes[:3], []time.Duration{10 * time.Second, 10 * time.Second, 0}) {
		l.t.Fatal("the hello or stream deadline changed or stayed armed")
	}
}

func (l *pendingLink) checkStopped(p *livePane, w *lifeWire) {
	l.t.Helper()
	synctest.Wait()
	if len(p.kick) != 0 {
		l.t.Fatal("unexpected queued kick")
	}
	p.kick <- struct{}{}
	time.Sleep(2*leaseRenew + time.Millisecond)
	l.receipt("retired after two ticks", p, w)
	w.checkClosed(l.t)
	if len(p.kick) != 1 || len(l.streams) != 1 || len(l.b.panes) != 0 || len(w.leases) != 0 {
		l.t.Error("reader, renewal loop or reconnect outlived close")
	}
}

func TestLifeOpenDuringHold(t *testing.T) {
	for _, mode := range []string{"quiet", "immediate_foreground", "retired"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				l := pendingFixture(t, gate)
				defer l.finish()
				l.b.Hold(true)
				if mode != "retired" {
					l.b.SetAway(true)
					time.Sleep(time.Second)
				}
				p := l.open()
				first := l.wire(1)
				p.Used()
				synctest.Wait()
				if mode == "retired" {
					p.Fit(0, 0)
					p.Term().Trim()
					time.Sleep(2 * time.Second)
					p.Close()
					time.Sleep(8*time.Second - time.Millisecond)
				} else {
					time.Sleep(9*time.Second - time.Nanosecond)
					synctest.Wait()
					p.mu.Lock()
					resting := p.resting
					p.mu.Unlock()
					if l.b.isQuiet() || resting {
						t.Fatal("background grace ended early")
					}
					if mode == "quiet" {
						p.Send([]byte("Q"))
					}
					time.Sleep(time.Nanosecond)
					synctest.Wait()
					if !l.b.isQuiet() || !p.resting {
						t.Fatal("background hold did not start at 10s")
					}
				}
				l.receipt("before open reply", p, first)
				if first.replied || p.ps != nil {
					t.Fatal("the first reply escaped its gate")
				}
				close(gate)
				l.checkClosing(p)
				if !first.replied || first.frameReads.Load() != 0 || len(l.first.frames) != 0 {
					t.Error("the rejected stream read or sent frames")
				}
				l.release()
				l.receipt("rejected open", p, first)
				first.checkClosed(t)
				if mode == "retired" {
					l.checkStopped(p, first)
					return
				}
				if mode == "quiet" {
					time.Sleep(2*leaseRenew + time.Millisecond)
					l.receipt("quiet after two ticks", p, first)
					if string(p.held) != "Q" || len(l.streams) != 1 || len(first.leases) != 0 || first.reading.Load() != 0 {
						t.Error("background hold replayed input, renewed or reconnected")
					}
				}
				at := time.Now()
				l.b.SetAway(false)
				synctest.Wait()
				if len(l.streams) != 2 {
					t.Fatalf("foreground opened %d streams in total, want 2", len(l.streams))
				}
				second := l.wire(2)
				l.receipt("foreground after rejected open", p, second)
				if time.Since(at) != 0 || p.ps == nil || p.resting || second.reading.Load() != 1 || len(second.input) != 0 {
					t.Fatal("foreground did not start one fresh reader immediately")
				}
				if mode == "quiet" && string(p.late) != "Q" {
					t.Error("old input must wait for a decision")
				}
				time.Sleep(2*leaseRenew + time.Millisecond)
				l.receipt("foreground after two ticks", p, second)
				if len(l.streams) != 2 || !slices.Equal(second.leases, [][2]int{{80, 24}, {80, 24}}) || len(first.leases) != 0 || len(l.first.frames) != 0 || first.reading.Load() != 0 || first.closes.Load() != 1 || first.eof.Load() != 1 || len(second.input) != 0 {
					t.Error("unexpected retry, renewal, input or close")
				}
			})
		})
	}
}

func TestLifeCloseOwner(t *testing.T) {
	for _, mode := range []string{"hush", "close", "reader"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := pendingFixture(t, nil)
				defer l.finish()
				p := l.open()
				w := l.wire(1)
				for _, s := range []string{"A", "B"} {
					p.Send([]byte(s))
					synctest.Wait()
				}
				if string(w.input) != "AB" || p.sending {
					t.Fatal("the unconfirmed input did not reach the synthetic peer")
				}
				switch mode {
				case "hush":
					go p.hush()
				case "close":
					go p.Close()
				case "reader":
					frame := binary.BigEndian.AppendUint32([]byte{dc.PaneFrameEnd}, 7)
					if _, err := w.peer.Write(append(frame, "restart"...)); err != nil {
						t.Fatal(err)
					}
				}
				l.checkClosing(p)
				if string(p.late) != "AB" {
					t.Errorf("before close returns, decision=%q, want AB", p.late)
				}
				go p.Close()
				synctest.Wait()
				if l.first.closing.Load() != 1 {
					t.Error("a second owner entered Close")
				}
				l.release()
				l.checkStopped(p, w)
				if string(p.late) != "AB" || string(w.input) != "AB" || l.first.closing.Load() != 1 {
					t.Error("close duplicated or lost uncertain input")
				}
			})
		})
	}
}
