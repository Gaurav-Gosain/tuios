package main

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestPausedPaneStopsRetrying(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLifeLink(t, nil)
		defer l.finish()
		p := l.open()
		first := l.wire(1)
		remote := p.remote
		retries := 0
		p.remote = func() (*dc.Remote, error) {
			if l.b.paused {
				retries++
				return nil, context.Canceled
			}
			return remote()
		}
		l.b.SetAway(true)
		time.Sleep(pauseAfter + time.Second)
		synctest.Wait()
		if !l.b.paused {
			t.Fatal("The app did not pause.")
		}
		_ = first.peer.Close()
		synctest.Wait()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if retries != 0 {
			t.Errorf("The pane tried to reconnect %d times while the app was paused.", retries)
		}
		c := l.b.newConn(saved{Name: "m"})
		c.t, c.r = l, dc.NewRemote(l, "test")
		l.b.mu.Lock()
		l.b.conns[0], l.b.paused = c, false
		l.b.mu.Unlock()
		l.b.SetAway(false)
		l.wire(2)
		if p.ps == nil {
			t.Fatal("The pane did not open on return.")
		}
	})
}

func TestPausedPaneRejectsLateOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		l := newLifeLink(t, gate)
		defer l.finish()
		l.b.SetAway(true)
		time.Sleep(pauseAfter - time.Second)
		p := l.open()
		first := l.wire(1)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		close(gate)
		synctest.Wait()
		if p.ps != nil || first.frameReads.Load() != 0 {
			t.Fatal("The pane started reading after the app paused.")
		}
		first.checkClosed(t)
	})
}
