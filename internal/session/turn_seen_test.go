package session

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func doneSeen(sess *Session, id string) bool {
	for _, w := range sess.windowSummaries() {
		if w.ID == id {
			return w.DoneSeen
		}
	}
	return false
}

func finishATurn(t *testing.T, sess *Session, id string) {
	t.Helper()
	report(t, sess, id, AgentStateWorking)
	report(t, sess, id, AgentStateDone)
}

// TestALateLookMarksOnlyTheTurnItSaw: a client pushes its focus with the
// version of the state it had. A turn that finished after that version was not
// on its screen.
func TestALateLookMarksOnlyTheTurnItSaw(t *testing.T) {
	for _, tc := range []struct {
		name string
		push func(sess *Session) *SessionState
	}{
		{"by version", func(sess *Session) *SessionState {
			push := clientSnapshot(sess)
			for i := range push.Windows {
				push.Windows[i].CompletionSeq, push.Windows[i].AgentState = 0, ""
			}
			return push
		}},
		{"by turn, without a version", (*Session).GetState},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess, id := bareSessionWithWindow(t)
			look := func() *SessionState {
				push := tc.push(sess)
				push.FocusedWindowID = id
				return push
			}
			finishATurn(t, sess, id)
			late := look()
			sess.UpdateStateFrom(look(), true)
			if !doneSeen(sess, id) {
				t.Fatal("a look at the first turn did not mark it")
			}
			finishATurn(t, sess, id)
			sess.UpdateStateFrom(late, true)
			if doneSeen(sess, id) {
				t.Fatal("a late look at the first turn marked the second one")
			}
			sess.UpdateStateFrom(look(), true)
			if !doneSeen(sess, id) {
				t.Fatal("a look at the second turn did not mark it")
			}
		})
	}
}

// TestALookMarksThePaneItsClientShowed: another client moved the session's
// focus. A push from a client that had not heard of it marks the pane that
// client showed, not the pane the session is on now.
func TestALookMarksThePaneItsClientShowed(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess, a, b := twoWindowSession(t, d, "looks")
	finishATurn(t, sess, a)
	finishATurn(t, sess, b)
	push := clientSnapshot(sess)
	push.FocusedWindowID, push.FocusUnmoved = a, true
	there := clientSnapshot(sess)
	there.FocusedWindowID = b
	sess.UpdateStateFrom(there, false)
	sess.UpdateStateFrom(push, true)
	if doneSeen(sess, b) {
		t.Error("the push marked a pane its client did not show")
	}
	if !doneSeen(sess, a) {
		t.Error("the push did not mark the pane its client showed")
	}
}

// TestDismissingATurnLeavesALaterOneUnread: the item in the Inbox names a turn.
func TestDismissingATurnLeavesALaterOneUnread(t *testing.T) {
	sess, id := bareSessionWithWindow(t)
	finishATurn(t, sess, id)
	finishATurn(t, sess, id)
	sess.MarkTurnSeen(id, 1)
	if doneSeen(sess, id) {
		t.Fatal("the first turn marked the second one")
	}
	sess.MarkTurnSeen(id, 2)
	if !doneSeen(sess, id) {
		t.Fatal("the second turn is not marked")
	}
}

// TestALiveUpgradeKeepsTheSeenMark passes a session through the record that
// the next daemon image reads.
func TestALiveUpgradeKeepsTheSeenMark(t *testing.T) {
	sess, id := bareSessionWithWindow(t)
	adopt := func() *Session {
		t.Helper()
		buf, err := json.Marshal(sess.handoffRecord())
		if err != nil {
			t.Fatal(err)
		}
		var rec handoffSession
		if err := json.Unmarshal(buf, &rec); err != nil {
			t.Fatal(err)
		}
		next, err := NewSession("next", &SessionConfig{}, 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(next.Stop)
		next.adoptState(rec.State, rec)
		return next
	}
	finishATurn(t, sess, id)
	if doneSeen(adopt(), id) {
		t.Fatal("the upgrade marked a turn nobody saw")
	}
	sess.MarkCompletionSeen(id)
	next := adopt()
	if !doneSeen(next, id) {
		t.Fatal("the upgrade lost the mark")
	}
	finishATurn(t, next, id)
	if doneSeen(next, id) {
		t.Fatal("the old mark covers a turn after the upgrade")
	}
}

// TestLooksShareAListingCheck: marks that come one after the other wake the
// listing no more often than any other change of the session does.
func TestLooksShareAListingCheck(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "mine")
	sess := makeSessionWithWindow(t, d, "work")
	const looks = 12
	for i := 1; i < looks; i++ {
		if _, err := sess.AddDaemonWindow(fmt.Sprintf("job-%02d", i), nil); err != nil {
			t.Fatal(err)
		}
	}
	windows := sess.GetState().Windows
	for _, w := range windows {
		finishATurn(t, sess, w.ID)
	}
	c := dialTUI(t, sp)
	if _, err := c.AttachSession("mine", false, 80, 24); err != nil {
		t.Fatal(err)
	}
	c.StartReadLoop()
	waitIdleSettled(t, []idleCounters{{"listing", &d.wakes.listingTicks}}, 2*listingPushGap, 30*time.Second)
	before, start := d.wakes.listingTicks.Load(), time.Now()
	for _, w := range windows {
		sess.MarkCompletionSeen(w.ID)
		time.Sleep(2 * listingPushSettle)
	}
	allowed := int64(time.Since(start)/listingPushGap) + 1
	if got := d.wakes.listingTicks.Load() - before; got < 1 || got > allowed {
		t.Errorf("%d looks made %d listing checks, want 1 to %d", looks, got, allowed)
	}
}
