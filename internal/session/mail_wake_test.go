package session

import (
	"strings"
	"testing"
	"time"
)

func heldWakeFixture(t *testing.T) (*Daemon, *Session, *verbConn, string, *PTY) {
	t.Helper()
	d, _, sess, c, _, b := queueFixture(t)
	d.mailWake.on.Store(true)
	d.mailWake.grace, d.mailWake.gap = 50*time.Millisecond, 50*time.Millisecond
	setAgentState(t, c, "work", b, "idle", "", "")
	pty, err := d.resolvePTYForTarget(sess, b)
	if err != nil {
		t.Fatal(err)
	}
	pty.humanKeyAt.Store(time.Now().Add(time.Hour).UnixNano())
	sendWakeMail(t, c, b)
	eventually(t, "the wake is queued", 5*time.Second, func() bool { return d.queue.count(b) == 1 })
	time.Sleep(200 * time.Millisecond)
	if paneShows(t, d, sess, b, "unread tuios") {
		t.Fatal("the wake was typed while a key of the person held it")
	}
	return d, sess, c, b, pty
}

func sendWakeMail(t *testing.T, c *verbConn, window string) {
	t.Helper()
	result(t, callP(c, t, "send-agent-message", map[string]any{"session": "work", "to": window, "text": "hello"}))
}

func hookNotice(t *testing.T, c *verbConn, window string) string {
	t.Helper()
	res := result(t, callP(c, t, "agent-mail-notice", map[string]any{"session": "work", "window": window, "lease": true}))
	notice, _ := res["notice"].(string)
	if notice != "" {
		result(t, callP(c, t, "agent-mail-notice", map[string]any{"session": "work", "window": window, "commit": res["lease"]}))
	}
	return notice
}

func releaseHeldWake(t *testing.T, c *verbConn, window string, pty *PTY) {
	t.Helper()
	pty.humanKeyAt.Store(0)
	setAgentState(t, c, "work", window, "working", "", "")
	setAgentState(t, c, "work", window, "idle", "", "")
}

// TestAHeldMailWakeLeavesTheNoticeToTheHook is issue #3187. A wake a draft
// holds in the queue has told the agent nothing, so the next hook announces
// the mail, and the wake is then dropped and not typed. Mail that comes after
// the hook still gets a wake of its own.
func TestAHeldMailWakeLeavesTheNoticeToTheHook(t *testing.T) {
	d, sess, c, b, pty := heldWakeFixture(t)
	if got := hookNotice(t, c, b); !strings.Contains(got, "1 unread tuios message") {
		t.Fatalf("with a wake held in the queue the hook announced %q, want the unread mail", got)
	}
	if got := hookNotice(t, c, b); got != "" {
		t.Fatalf("the next hook announced the same mail again: %q", got)
	}
	releaseHeldWake(t, c, b, pty)
	eventually(t, "the held wake is dropped", 5*time.Second, func() bool { return d.queue.count(b) == 0 })
	time.Sleep(300 * time.Millisecond)
	if paneShows(t, d, sess, b, "unread tuios") {
		t.Fatal("the wake was typed for mail the hook had announced")
	}
	sendWakeMail(t, c, b)
	eventually(t, "later mail wakes the agent", 5*time.Second, func() bool { return paneShows(t, d, sess, b, "2 unread tuios messages") })
}

// TestATypedMailWakeLeavesTheHookNothing: once the held wake is typed, it has
// announced its mail and the mail that came while it waited, so the hook of
// the turn it starts says nothing.
func TestATypedMailWakeLeavesTheHookNothing(t *testing.T) {
	d, sess, c, b, pty := heldWakeFixture(t)
	sendWakeMail(t, c, b)
	releaseHeldWake(t, c, b, pty)
	eventually(t, "the wake is typed", 5*time.Second, func() bool { return paneShows(t, d, sess, b, "2 unread tuios messages") })
	if got := hookNotice(t, c, b); got != "" {
		t.Fatalf("the hook announced mail the wake had typed: %q", got)
	}
}

// TestAHeldMailWakeOutlivesAHookThatFailed: a hook that takes the notice and
// never commits it told the agent nothing, so the mail still wakes the agent
// when the lease ends.
func TestAHeldMailWakeOutlivesAHookThatFailed(t *testing.T) {
	d, sess, c, b, pty := heldWakeFixture(t)
	result(t, callP(c, t, "agent-mail-notice", map[string]any{"session": "work", "window": b, "lease": true}))
	d.mailWake.mu.Lock()
	d.mailWake.grace = noticeLease + 500*time.Millisecond
	d.mailWake.mu.Unlock()
	releaseHeldWake(t, c, b, pty)
	eventually(t, "the wake is dropped while the lease runs", 2*time.Second, func() bool { return d.queue.count(b) == 0 })
	if paneShows(t, d, sess, b, "unread tuios") {
		t.Fatal("the wake was typed while a hook held the notice")
	}
	eventually(t, "the mail wakes the agent after the lease", 10*time.Second, func() bool { return paneShows(t, d, sess, b, "1 unread tuios message.") })
}

// TestAnUntypedWakeGivesItsNoticeBack: a wake that could not be written to the
// pane announced nothing, also when a hook's lease ran out on the mark before.
func TestAnUntypedWakeGivesItsNoticeBack(t *testing.T) {
	b := newAgentBus()
	b.noticed = map[string]noticeMark{"w": {id: 3, session: "s", lease: 1, leaseTo: 7, leaseUntil: time.Now().Add(-time.Second)}}
	if !b.claimNotice("s", "w", 7, 3) {
		t.Fatal("the wake could not claim the mail")
	}
	b.unclaimNotice("w", 7, 3)
	if got := b.noticed["w"].effective(time.Now()); got != 3 {
		t.Fatalf("the notice mark is %d after the wake was not typed, want 3", got)
	}
}
