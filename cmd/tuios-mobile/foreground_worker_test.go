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

type pauseWorkerLink struct {
	*lifeLink
	first             atomic.Bool
	delivered, resume chan struct{}
}

type pauseWorkerWire struct {
	net.Conn
	link *pauseWorkerLink
	once sync.Once
}

func (l *pauseWorkerLink) Open(ctx context.Context, opts dc.OpenOptions) (net.Conn, error) {
	c, err := l.lifeLink.Open(ctx, opts)
	if err != nil || !l.first.CompareAndSwap(false, true) {
		return c, err
	}
	return &pauseWorkerWire{Conn: c, link: l}, nil
}

func (w *pauseWorkerWire) Write(data []byte) (int, error) {
	n, err := w.Conn.Write(data)
	if err == nil && n == 9 && data[0] == dc.PaneFrameLease && binary.BigEndian.Uint32(data[5:]) == 0 {
		w.once.Do(func() { close(w.link.delivered); <-w.link.resume })
	}
	return n, err
}

func TestForegroundLatePauseWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &pauseWorkerLink{lifeLink: newLifeLink(t, nil), delivered: make(chan struct{}), resume: make(chan struct{})}
		c := l.b.conns[0]
		c.t, c.r = l, dc.NewRemote(l, "test")
		defer l.finish()
		resume := sync.OnceFunc(func() { close(l.resume) })
		defer resume()
		l.b.Hold(true)
		p := l.open()
		old := l.wire(1)
		l.receipt("initial", p, old)
		initial := p.ps
		if initial == nil || old.reading.Load() != 1 {
			t.Fatal("the first reader did not start")
		}
		time.Sleep(time.Second)
		l.b.SetAway(true)
		time.Sleep(pauseAfter)
		synctest.Wait()
		select {
		case <-l.delivered:
		default:
			t.Fatal("the old lease release did not reach the peer")
		}
		l.receipt("pause worker inside release", p, old)
		if !l.b.isQuiet() || !p.resting || !slices.Equal(old.leases, [][2]int{{80, 24}, {0, 0}}) {
			t.Fatal("the old lease was not released during hold")
		}
		reason := "the daemon stopped"
		end := binary.BigEndian.AppendUint32([]byte{dc.PaneFrameEnd}, uint32(len(reason)))
		if _, err := old.peer.Write(append(end, reason...)); err != nil {
			t.Fatal(err)
		}
		l.receipt("old reader exited", p, old)
		old.checkClosed(t)
		if p.ps != nil || len(l.streams) != 1 || !l.b.isQuiet() {
			t.Fatal("the old reader did not detach before foreground")
		}
		time.Sleep(100 * time.Millisecond)
		l.b.SetAway(false)
		second := l.wire(2)
		l.receipt("replacement before worker returns", p, second)
		installed := p.ps
		if installed == nil || installed == initial || !second.replied || second.reading.Load() != 1 || second.closes.Load() != 0 || second.eof.Load() != 0 {
			t.Fatal("the replacement was not active before releasing the worker")
		}
		time.Sleep(100 * time.Millisecond)
		resume()
		l.receipt("replacement after worker returns", p, second)
		if p.ps != installed || second.reading.Load() != 1 || second.closes.Load() != 0 || second.eof.Load() != 0 {
			t.Error("the obsolete pause worker closed the replacement")
		}
		time.Sleep(2*leaseRenew + time.Millisecond)
		l.receipt("replacement after two ticks", p, second)
		t.Logf("%v opens=%d", time.Since(l.start), len(l.streams))
		if len(l.streams) > 2 {
			l.receipt("unexpected third stream", p, l.streams[2])
		}
		if len(l.streams) != 2 || len(l.b.panes) != 1 || p.ps != installed || !slices.Equal(second.leases, [][2]int{{80, 24}, {80, 24}}) {
			t.Error("the replacement must remain the sole reader and renew twice without another open")
		}
		old.checkClosed(t)
	})
}
