package session

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestExpeditedChildrenShareTheShortGap(t *testing.T) {
	for _, read := range []string{"older", "newer"} {
		t.Run(read, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := clockMailPane(t)
				w := &p.d.mailWake
				w.mu.Lock()
				w.recent = map[string]time.Time{p.window: time.Now()}
				w.mu.Unlock()
				time.Sleep(time.Second)
				a := p.mail("first child")
				p.d.hurryMailWake(p.window, a)
				time.Sleep(time.Second)
				b := p.mail("second child")
				p.d.hurryMailWake(p.window, b)
				time.Sleep(time.Second)
				if read == "newer" {
					p.readNewest(t, b)
				} else if r := p.d.agents.collect(p.sess.ID, readQuery{inbox: p.window, unreadOnly: true, thread: a}); r.MarkedRead != 1 {
					t.Fatal("missing first message")
				}
				time.Sleep(2 * time.Second)
				synctest.Wait()
				p.queuedWake(t)
			})
		})
	}
}
