package session

import (
	"testing"
	"time"
)

func pendingWake(t *testing.T) *mailPane {
	t.Helper()
	d, _ := startTestDaemon(t)
	d.mailWake.grace, d.mailWake.gap, d.queue.rest = time.Hour, time.Hour, time.Hour
	d.SetMailWake(true)
	sess, a, b := twoWindowSession(t, d, "proof")
	if _, _, err := sess.ApplyAgentReport(b, AgentReport{State: AgentStateIdle, Source: AgentSourceReport}); err != nil {
		t.Fatal(err)
	}
	return &mailPane{d: d, sess: sess, lead: a, window: b}
}

func (p *mailPane) fireWake(t *testing.T) {
	t.Helper()
	w := &p.d.mailWake
	w.mu.Lock()
	pane := w.panes[p.window]
	var timer *mailWakeTimer
	if pane != nil && pane.timer != nil && pane.timer.Stop() {
		timer = pane.timer
		timer.grace = 0
	}
	w.mu.Unlock()
	if timer == nil {
		t.Fatal("no wake timer is pending")
	}
	p.d.mailWakeLook(p.window, timer)
}

func (p *mailPane) queuedWake(t *testing.T) *queueEntry {
	t.Helper()
	q := &p.d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	pane := q.panes[p.window]
	if pane == nil || len(pane.entries) != 1 || !pane.entries[0].mailWake {
		t.Fatal("expected one mail wake")
	}
	return pane.entries[0]
}

func (p *mailPane) readNewest(t *testing.T, id uint64) {
	t.Helper()
	got := p.d.agents.collect(p.sess.ID, readQuery{inbox: p.window, unreadOnly: true, limit: 1})
	if got.MarkedRead != 1 || len(got.Messages) != 1 || got.Messages[0].ID != id {
		t.Fatalf("expected to read only message %d, got %+v", id, got)
	}
}

func (p *mailPane) expireLease() {
	b := p.d.agents
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.noticed[p.window]
	m.leaseUntil = time.Now().Add(-time.Second)
	b.noticed[p.window] = m
}

func (p *mailPane) endAgent() {
	p.d.noteQueueEvent(p.sess.Name(), SessionEvent{Type: EventAgentState, Window: p.window, State: AgentStateNone.Name()})
}

func TestWakeUndoKeepsOnlyCommittedMail(t *testing.T) {
	for _, outcome := range []string{"expired", "committed", "newer commit"} {
		t.Run(outcome, func(t *testing.T) {
			p := pendingWake(t)
			b := p.d.agents
			first := p.mail("first")
			_, fresh, token := b.takeNotice(p.sess.ID, p.window, false, true)
			if !fresh || token == 0 {
				t.Fatal("the hook has no lease")
			}
			second := p.mail("second")
			p.fireWake(t)
			_, undo, ok := p.queuedWake(t).recheck()
			if !ok {
				t.Fatal("the wake could not claim the second message")
			}
			want := uint64(0)
			switch outcome {
			case "committed":
				if !b.commitNotice(p.window, token) {
					t.Fatal("the hook could not commit its lease")
				}
				want = first
			case "newer commit":
				want = p.mail("third")
				if _, fresh, _ := b.takeNotice(p.sess.ID, p.window, false, false); !fresh {
					t.Fatal("the hook could not announce the third message")
				}
				p.readNewest(t, want)
			}
			undo()
			p.readNewest(t, second)
			p.endAgent()
			p.expireLease()
			sum, mark := b.unannounced(p.sess.ID, p.window)
			if sum.unread != 1 || sum.newest != first || mark != want {
				t.Fatalf("unread %+v, announced through %d, want only %d unread and announced through %d", sum, mark, first, want)
			}
			if _, fresh, _ := b.takeNotice(p.sess.ID, p.window, false, false); fresh != (want == 0) {
				t.Fatalf("hook reported fresh mail %v after %s", fresh, outcome)
			}
		})
	}
}

func TestWakeRechecksTheNewestUnreadMessage(t *testing.T) {
	for _, mode := range []string{"committed", "leased"} {
		t.Run(mode, func(t *testing.T) {
			p := pendingWake(t)
			p.mail("old")
			if _, fresh, _ := p.d.agents.takeNotice(p.sess.ID, p.window, false, mode == "leased"); !fresh {
				t.Fatal("missing hook notice")
			}
			newest := p.mail("new")
			p.fireWake(t)
			p.readNewest(t, newest)
			if text, _, ok := p.queuedWake(t).recheck(); ok {
				t.Fatalf("the wake repeated the old notice %q", text)
			}
		})
	}
}

func TestHandoffOfAClaimWithAnExpiredLease(t *testing.T) {
	for _, outcome := range []string{"stalled", "removed", "submitted", "hook committed", "newer commit"} {
		t.Run(outcome, func(t *testing.T) {
			p := pendingWake(t)
			b := p.d.agents
			want := p.mail("first")
			if _, fresh, _ := b.takeNotice(p.sess.ID, p.window, false, false); !fresh {
				t.Fatal("missing first notice")
			}
			second := p.mail("second")
			_, _, token := b.takeNotice(p.sess.ID, p.window, false, true)
			if token == 0 {
				t.Fatal("missing hook lease")
			}
			p.expireLease()
			p.fireWake(t)
			e := p.queuedWake(t)
			if _, _, ok := e.recheck(); !ok {
				t.Fatal("missing claim after expiry")
			}
			q := &p.d.queue
			q.mu.Lock()
			e.state = queueStalled
			if outcome == "submitted" {
				e.submitted = time.Now().UnixNano()
				want = second
			}
			q.mu.Unlock()
			e.done(PromptStalled)
			switch outcome {
			case "removed":
				p.removeWake(e)
			case "hook committed":
				if !b.commitNotice(p.window, token) {
					t.Fatal("the hook could not commit")
				}
				want = second
			case "newer commit":
				want = p.mail("third")
				if _, fresh, _ := b.takeNotice(p.sess.ID, p.window, false, false); !fresh {
					t.Fatal("the hook missed the third message")
				}
			}
			mail, wakes := p.d.snapshotMail()
			next := newAgentBus()
			next.restore(mail, nil)
			if _, mark := next.unannounced(p.sess.ID, p.window); mark != want {
				t.Errorf("the new daemon announced through %d, want %d", mark, want)
			}
			if _, mark := b.unannounced(p.sess.ID, p.window); mark < second {
				t.Error("handoff changed the running daemon")
			}
			retry := outcome == "stalled" || outcome == "removed"
			if retry && (len(wakes) != 1 || len(wakes[0].Senders) == 0) {
				t.Fatalf("handoff lost the sender %v", wakes)
			}
			if _, fresh, _ := next.takeNotice(p.sess.ID, p.window, false, false); fresh != retry {
				t.Fatalf("the new daemon reported fresh mail %v after %s", fresh, outcome)
			}
		})
	}
}

func TestCancelReleasesAnUnsubmittedMailClaim(t *testing.T) {
	p := pendingWake(t)
	p.mail("waiting")
	p.fireWake(t)
	e := p.queuedWake(t)
	if _, _, ok := e.recheck(); !ok {
		t.Fatal("missing claim")
	}
	q := &p.d.queue
	q.mu.Lock()
	e.state = queueStalled
	q.mu.Unlock()
	e.done(PromptStalled)
	c := dialVerb(t, p.d.manager.SocketPath())
	result(t, callP(c, t, "cancel-queued", map[string]any{"session": "proof", "id": e.id}))
	if _, fresh, _ := p.d.agents.takeNotice(p.sess.ID, p.window, false, false); !fresh {
		t.Error("the cancelled paste hid the mail from the hook")
	}
	p.mail("next")
	p.fireWake(t)
	p.queuedWake(t)
}

func TestOldUndoCannotReleaseANewClaimForTheSameMail(t *testing.T) {
	p := pendingWake(t)
	id := p.mail("waiting")
	p.fireWake(t)
	e := p.queuedWake(t)
	_, undo, ok := e.recheck()
	if !ok {
		t.Fatal("missing first claim")
	}
	undo()
	if _, _, ok := e.recheck(); !ok {
		t.Fatal("missing retry")
	}
	undo()
	if _, mark := p.d.agents.unannounced(p.sess.ID, p.window); mark != id {
		t.Fatal("the old undo released the retry")
	}
}

func TestHandoffDuringWakeCancellation(t *testing.T) {
	for _, outcome := range []string{"cancelled", "submitted", "committed"} {
		t.Run(outcome, func(t *testing.T) {
			p := pendingWake(t)
			b := p.d.agents
			want := p.mail("first")
			if _, fresh, _ := b.takeNotice(p.sess.ID, p.window, false, false); !fresh {
				t.Fatal("missing notice")
			}
			next := p.mail("second")
			unread := 2
			p.fireWake(t)
			e := p.queuedWake(t)
			if _, _, ok := e.recheck(); !ok {
				t.Fatal("missing claim")
			}
			type snapshot struct {
				mail  handoffMail
				wakes []handoffWake
				rows  []*logRow
			}
			saved := make(chan snapshot, 1)
			q := &p.d.queue
			q.mu.Lock()
			e.state = queueStalled
			if outcome == "submitted" {
				e.submitted = time.Now().UnixNano()
				want = next
			}
			done := e.done
			e.done = func(status string) {
				mail, wakes := p.d.snapshotMail()
				rows, _ := p.d.messageRows(true)
				saved <- snapshot{mail, wakes, rows}
				done(status)
			}
			q.mu.Unlock()
			if outcome == "committed" {
				unread++
				want = p.mail("third")
				if _, fresh, _ := b.takeNotice(p.sess.ID, p.window, false, false); !fresh {
					t.Fatal("missing newer commit")
				}
			}
			c := dialVerb(t, p.d.manager.SocketPath())
			result(t, callP(c, t, "cancel-queued", map[string]any{"session": "proof", "id": e.id}))
			var before snapshot
			select {
			case before = <-saved:
			default:
				t.Fatal("missing cancellation callback")
			}
			after, wakes := p.d.snapshotMail()
			rows, _ := p.d.messageRows(true)
			for _, s := range []snapshot{before, {after, wakes, rows}} {
				var announced uint64
				for _, r := range s.rows {
					if r.Window != p.window {
						continue
					}
					if r.Op == rowNotice {
						announced = r.N
					}
					if r.Op == rowWake && r.Sender.ID == next {
						t.Error("the archive would retry the cancelled wake")
					}
				}
				if announced != want {
					t.Errorf("the archive announced through %d, want %d", announced, want)
				}
				for _, w := range s.wakes {
					for _, sender := range w.Senders {
						if sender.ID == next {
							t.Error("handoff would retry the cancelled wake")
						}
					}
				}
				restored := newAgentBus()
				restored.restore(s.mail, nil)
				sum, mark := restored.unannounced(p.sess.ID, p.window)
				if mark != want || sum.unread != unread {
					t.Errorf("got mark %d and %d unread, want mark %d with no new read receipts", mark, sum.unread, want)
				}
				if _, fresh, _ := restored.takeNotice(p.sess.ID, p.window, false, false); fresh != (outcome == "cancelled") {
					t.Errorf("unexpected hook freshness %v", fresh)
				}
			}
		})
	}
}

func TestDisablingWakesSettlesStalledMail(t *testing.T) {
	for _, submitted := range []bool{false, true} {
		name := "before Enter"
		if submitted {
			name = "after Enter"
		}
		t.Run(name, func(t *testing.T) {
			p := pendingWake(t)
			id := p.mail("first")
			p.fireWake(t)
			e := p.queuedWake(t)
			if _, _, ok := e.recheck(); !ok {
				t.Fatal("missing claim")
			}
			q := &p.d.queue
			q.mu.Lock()
			e.state = queueStalled
			var want uint64
			if submitted {
				e.submitted = time.Now().UnixNano()
				want = id
			}
			q.mu.Unlock()
			e.done(PromptStalled)
			p.d.SetMailWake(false)
			if q.count(p.window) != 0 {
				t.Error("the stall can still retry after disable")
			}
			mail, wakes := p.d.snapshotMail()
			restored := newAgentBus()
			restored.restore(mail, nil)
			if len(wakes) != 0 {
				t.Fatal("a disabled wake survived handoff")
			}
			if sum, mark := restored.unannounced(p.sess.ID, p.window); mark != want || sum.unread != 1 {
				t.Errorf("restored mark %d and %d unread, want %d and 1", mark, sum.unread, want)
			}
			p.d.SetMailWake(true)
			p.readNewest(t, p.mail("second"))
			p.fireWake(t)
			if _, fresh, _ := p.d.agents.takeNotice(p.sess.ID, p.window, false, false); fresh == submitted {
				t.Errorf("unexpected hook freshness %v", fresh)
			}
			if _, fresh, _ := restored.takeNotice(p.sess.ID, p.window, false, false); fresh == submitted {
				t.Errorf("unexpected restored hook freshness %v", fresh)
			}
		})
	}
}

func TestHandoffAfterRefusalKeepsTheLeaseRetry(t *testing.T) {
	p := pendingWake(t)
	p.mail("waiting")
	p.fireWake(t)
	e := p.queuedWake(t)
	if _, fresh, token := p.d.agents.takeNotice(p.sess.ID, p.window, false, true); !fresh || token == 0 {
		t.Fatal("missing lease")
	}
	q := &p.d.queue
	q.mu.Lock()
	e.state = queueDelivering
	q.mu.Unlock()
	if _, _, ok := e.recheck(); ok {
		t.Fatal("a lease should prevent the claim")
	}
	p.removeWake(e)
	mail, wakes := p.d.snapshotMail()
	if len(wakes) != 1 || len(wakes[0].Senders) != 1 || mail.Noticed[p.window].ID != 0 {
		t.Error("the snapshot lost the refused sender")
	}
	e.done(queueRefused)
	p.expireLease()
	p.fireWake(t)
	p.queuedWake(t)
}
