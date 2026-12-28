package main

import (
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestInputDuringHandoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old, next := newLifeLink(t, nil), newLifeLink(t, nil)
		defer next.finish()
		defer old.finish()
		p := old.open()
		first := old.wire(1)
		c := old.b.conns[0]
		c.mute, c.nudged = true, time.Now()
		p.Send([]byte("A"))
		synctest.Wait()
		if waiting, late := p.Unsent(); waiting != 1 || late != 0 {
			t.Fatalf("before reconnect: %d waiting, %d late", waiting, late)
		}

		c.adopt(t.Context(), &opened{t: next, r: dc.NewRemote(next, "test")})
		synctest.Wait()
		p.Send([]byte("B"))
		synctest.Wait()
		if len(first.input) != 0 {
			t.Errorf("the old stream received %q", first.input)
		}
		_ = first.peer.Close()
		synctest.Wait()
		time.Sleep(time.Second)
		second := next.wire(1)
		p.Send([]byte("C"))
		old.b.kickPanes()
		synctest.Wait()
		if waiting, late := p.Unsent(); string(second.input) != "ABC" || waiting != 0 || late != 0 {
			t.Fatalf("new stream received %q, want ABC once, %d waiting, %d late", second.input, waiting, late)
		}
	})
}
