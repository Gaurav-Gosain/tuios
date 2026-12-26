package session

import (
	"strings"
	"testing"
	"time"
)

func heldWakeFixture(t *testing.T) (*mailPane, *verbConn) {
	t.Helper()
	p := newMailPane(t, "claude", "claude-code", proofClaudeBox+proofReadLine)
	p.pty.humanKeyAt.Store(time.Now().Add(time.Hour).UnixNano())
	p.mail("first")
	eventually(t, "the wake is queued", 5*time.Second, func() bool { return p.d.queue.count(p.window) == 1 })
	time.Sleep(200 * time.Millisecond)
	if got := p.received(); got != "" {
		t.Fatalf("the wake was typed while a key of the person held it: %q", got)
	}
	return p, dialVerb(t, p.d.manager.SocketPath())
}

func hookNotice(t *testing.T, c *verbConn, window string) string {
	t.Helper()
	res := result(t, callP(c, t, "agent-mail-notice", map[string]any{"session": "proof", "window": window, "lease": true}))
	notice, _ := res["notice"].(string)
	if notice != "" {
		result(t, callP(c, t, "agent-mail-notice", map[string]any{"session": "proof", "window": window, "commit": res["lease"]}))
	}
	return notice
}

func (p *mailPane) release() {
	p.pty.humanKeyAt.Store(0)
	p.d.nudgeQueued(p.window)
}

// TestAHeldMailWakeLeavesTheNoticeToTheHook is issue #3187. A wake a draft
// holds in the queue has told the agent nothing, so the next hook announces
// the mail, and the wake is then dropped and not typed. Mail that comes after
// the hook still gets a wake of its own.
func TestAHeldMailWakeLeavesTheNoticeToTheHook(t *testing.T) {
	p, c := heldWakeFixture(t)
	if got := hookNotice(t, c, p.window); !strings.Contains(got, "1 unread tuios message") {
		t.Fatalf("with a wake held in the queue the hook announced %q, want the unread mail", got)
	}
	if got := hookNotice(t, c, p.window); got != "" {
		t.Fatalf("the next hook announced the same mail again: %q", got)
	}
	p.release()
	eventually(t, "the held wake is dropped", 5*time.Second, func() bool { return p.d.queue.count(p.window) == 0 })
	time.Sleep(300 * time.Millisecond)
	if got := p.received(); got != "" {
		t.Fatalf("the wake was typed for mail the hook had announced: %q", got)
	}
	p.mail("second")
	eventually(t, "later mail wakes the agent", 5*time.Second, func() bool { return strings.Contains(p.received(), "2 unread tuios messages") })
}

// TestATypedMailWakeLeavesTheHookNothing: once the held wake is typed, it has
// announced its mail and the mail that came while it waited, so the hook of
// the turn it starts says nothing.
func TestATypedMailWakeLeavesTheHookNothing(t *testing.T) {
	p, c := heldWakeFixture(t)
	p.mail("second")
	p.release()
	eventually(t, "the wake is typed", 5*time.Second, func() bool { return strings.Contains(p.received(), "2 unread tuios messages") })
	if got := hookNotice(t, c, p.window); got != "" {
		t.Fatalf("the hook announced mail the wake had typed: %q", got)
	}
}

// TestAHeldMailWakeOutlivesAHookThatFailed: a hook that takes the notice and
// never commits it told the agent nothing, so the mail still wakes the agent
// when the lease ends.
func TestAHeldMailWakeOutlivesAHookThatFailed(t *testing.T) {
	p, c := heldWakeFixture(t)
	result(t, callP(c, t, "agent-mail-notice", map[string]any{"session": "proof", "window": p.window, "lease": true}))
	p.release()
	eventually(t, "the wake is dropped while the lease runs", 2*time.Second, func() bool { return p.d.queue.count(p.window) == 0 })
	if got := p.received(); got != "" {
		t.Fatalf("the wake was typed while a hook held the notice: %q", got)
	}
	eventually(t, "the mail wakes the agent after the lease", 10*time.Second, func() bool { return strings.Contains(p.received(), "1 unread tuios message.") })
}

// TestAnUntypedWakeGivesItsNoticeBack: a wake that could not be written to the
// pane announced nothing, also when a hook's lease ran out on the mark before.
func TestAnUntypedWakeGivesItsNoticeBack(t *testing.T) {
	b := busWith("s")
	b.nextID = 6
	msg := mustMail(t, b, "s", AgentMessage{Kind: agentMsgDirect, To: "w", Text: "waiting"})
	b.noticed = map[string]noticeMark{"w": {id: 3, sid: "s", lease: 1, leaseTo: msg.ID, leaseUntil: time.Now().Add(-time.Second)}}
	_, claim := b.claimNotice("s", "w", 3)
	if claim == nil {
		t.Fatal("the wake could not claim the mail")
	}
	b.finishNotice("w", claim, false)
	if got := b.noticed["w"].effective(time.Now()); got != 3 {
		t.Fatalf("the notice mark is %d after the wake was not typed, want 3", got)
	}
}

// TestAWakeWithNoBoxToReadLeavesTheNoticeToTheHook: the daemon tries to type
// the wake, and the proof of the empty prompt box refuses it. The try gives the
// notice back, so the hook still announces the mail.
func TestAWakeWithNoBoxToReadLeavesTheNoticeToTheHook(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "printf '\\033[?2004h'\n"+proofReadLine)
	p.mail("first")
	eventually(t, "the lead is told", 5*time.Second, p.toldLead(mailHeldBox))
	c := dialVerb(t, p.d.manager.SocketPath())
	if got := hookNotice(t, c, p.window); !strings.Contains(got, "1 unread tuios message") {
		t.Fatalf("after a try that typed nothing the hook announced %q, want the unread mail", got)
	}
	if got := p.received(); got != "" {
		t.Fatalf("the agent took %q", got)
	}
}

func TestMailWakeRechecksLeasedNotice(t *testing.T) {
	for _, tc := range []struct {
		name   string
		commit bool
	}{{"expires", false}, {"committed", true}} {
		t.Run(tc.name, func(t *testing.T) {
			p := newMailPane(t, "claude", "claude-code", proofClaudeBox+proofReadLine)
			w := &p.d.mailWake
			w.mu.Lock()
			grace := w.grace
			w.grace = time.Hour
			w.mu.Unlock()
			p.mail("first")
			_, fresh, token := p.d.agents.takeNotice(p.sess.ID, p.window, false, true)
			if !fresh || token == 0 {
				t.Fatal("expected a leased notice")
			}
			w.mu.Lock()
			w.grace = grace
			w.mu.Unlock()
			p.fireWake(t)
			if w.count.Load() != 1 || p.d.queue.count(p.window) != 0 {
				t.Fatal("the wake must wait for the lease")
			}
			if tc.commit {
				if !p.d.agents.commitNotice(p.window, token) {
					t.Fatal("the lease could not be committed")
				}
				eventually(t, "the wake finishes", noticeLease+3*time.Second, func() bool {
					return w.count.Load() == 0
				})
				if got := p.received(); got != "" {
					t.Fatalf("a committed notice also woke the pane: %q", got)
				}
				return
			}
			eventually(t, "the expired notice wakes the pane", noticeLease+3*time.Second, func() bool {
				return strings.Contains(p.received(), "1 unread tuios message.")
			})
		})
	}
}
