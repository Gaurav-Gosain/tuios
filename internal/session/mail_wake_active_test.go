package session

import (
	"strings"
	"testing"
	"time"
)

func TestDisableAroundTheSubmissionStamp(t *testing.T) {
	for _, when := range []string{"before", "after"} {
		t.Run(when, func(t *testing.T) {
			p := pendingWake(t)
			id := p.mail("submitted")
			p.fireWake(t)
			e := p.queuedWake(t)
			if _, _, ok := e.recheck(); !ok {
				t.Fatal("missing claim")
			}
			q := &p.d.queue
			q.mu.Lock()
			e.state, e.typing = queueDelivering, true
			q.typing++
			q.mu.Unlock()
			if when == "before" {
				p.d.SetMailWake(false)
			}
			q.submitted(e)
			if when == "after" {
				p.d.SetMailWake(false)
			}
			mail, wakes := p.d.snapshotMail()
			restored := newAgentBus()
			restored.restore(mail, nil)
			if len(wakes) != 0 {
				t.Error("submitted mail has a pending wake")
			}
			for _, bus := range []*agentBus{p.d.agents, restored} {
				if sum, mark := bus.unannounced(p.sess.ID, p.window); mark != id || sum.unread != 1 {
					t.Errorf("got mark %d with %d unread, want %d with one unread", mark, sum.unread, id)
				}
			}
			p.removeWake(e)
			e.done(PromptSent)
		})
	}
}

func TestDisableAfterTheMailBody(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", proofClaudeBox+proofReadLine)
	q := &p.d.queue
	q.mu.Lock()
	q.beforeType = func(string) { q.mu.Lock(); q.quiet = time.Hour; q.mu.Unlock() }
	q.mu.Unlock()
	p.mail("waiting")
	eventually(t, "the body reaches the pane", 5*time.Second, func() bool { return strings.Contains(p.received(), bracketedPasteEnd) })
	p.d.SetMailWake(false)
	paintPane(t, p.pty, proofBox+"\r\n❯ waiting\r\n"+proofBox)
	eventually(t, "the writer leaves the queue", 3*time.Second, func() bool {
		q.mu.Lock()
		defer q.mu.Unlock()
		pq := q.panes[p.window]
		return pq == nil || !pq.delivering
	})
	if got := p.received(); strings.Contains(got, "\r") || !strings.Contains(got, "waiting") {
		t.Errorf("unexpected input %q", got)
	}
	if n := q.count(p.window); n != 0 {
		t.Errorf("the disabled wake still holds %d queue slots", n)
	}
	if _, fresh, _ := p.d.agents.takeNotice(p.sess.ID, p.window, false, false); !fresh {
		t.Error("the hook cannot announce the unsubmitted mail")
	}
}
