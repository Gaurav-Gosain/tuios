package session

import (
	"sync"
	"testing"
	"time"
)

func TestMailReadDuringDeliveryHold(t *testing.T) {
	for _, change := range []string{"all", "newest", "older", "leased", "disabled"} {
		t.Run(change, func(t *testing.T) {
			p := newMailPane(t, "claude", "claude-code", proofClaudeBox+proofReadLine)
			p.d.promptStallOverride = 100 * time.Millisecond
			w := &p.d.mailWake
			w.mu.Lock()
			w.grace = time.Hour
			w.mu.Unlock()
			q := &p.d.queue
			q.mu.Lock()
			q.rest = time.Hour
			q.mu.Unlock()
			b := p.d.agents
			first := p.mail("first")
			if change == "leased" {
				if _, fresh, token := b.takeNotice(p.sess.ID, p.window, false, true); !fresh || token == 0 {
					t.Fatal("missing lease")
				}
			}
			if change == "newest" || change == "older" || change == "leased" {
				p.mail("second")
			}
			p.fireWake(t)
			e := p.queuedWake(t)
			target, ok := findWindowState(p.sess.GetState(), p.window)
			if !ok {
				t.Fatal("missing window")
			}
			release := sync.OnceFunc(p.pty.deliveryHold.take())
			defer release()
			done := make(chan string, 1)
			go func() {
				status, _, _, _ := p.d.typeQueued(p.sess, &target, e)
				done <- status
			}()
			eventually(t, "the sender waits to paste", time.Second, p.pty.ownsText)
			if change == "disabled" {
				p.d.SetMailWake(false)
			} else {
				query := readQuery{inbox: p.window, unreadOnly: true, limit: 1}
				if change == "older" {
					query.thread = first
				}
				if r := b.collect(p.sess.ID, query); r.MarkedRead != 1 {
					t.Fatalf("expected one read, got %+v", r)
				}
			}
			release()
			status := <-done
			if got := p.received(); status != PromptNotSent || got != "" || p.pty.ownsText() {
				t.Errorf("status %s, input %q, owns text %v", status, got, p.pty.ownsText())
			}
			if change == "leased" {
				p.expireLease()
			}
			sum, mark := b.unannounced(p.sess.ID, p.window)
			want := 1
			if change == "all" {
				want = 0
			}
			if mark != 0 || sum.unread != want {
				t.Fatalf("announced through %d, unread %d, want 0 and %d", mark, sum.unread, want)
			}
		})
	}
}
