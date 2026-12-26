package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestCockpitAnswerWithoutAdvance(t *testing.T) {
	for _, tc := range []struct {
		name                string
		closeFirst, advance bool
	}{
		{"reply first", false, false},
		{"row removed first", true, false},
		{"advance enabled", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := heldApproval("1", "r1", session.ApprovalOnce)
			b := heldApproval("2", "r2", session.ApprovalOnce)
			b.Summary = "approve Bash: go vet"
			c := heldApproval("3", "r3", session.ApprovalOnce)
			a.Since, b.Since, c.Since = a.Since-2000000000, a.Since-1000000000, a.Since
			m, daemon := approvalsOS(t, a, b, c)
			m.UserConfig.Agents.AnswerAdvance = &tc.advance
			if !m.cockpitSelectKey("i:" + a.ID) {
				t.Fatal("Missing first approval")
			}
			if tc.closeFirst {
				m.inboxLandOn("late")
			}
			at := m.Inbox.ck.idx
			m.renderInbox()
			settleShown(m)
			cmd, handled := letterEnter(m, "a")
			if !handled || cmd == nil {
				t.Fatalf("First answer did not reach the daemon: %s", lastNote(m))
			}
			result, ok := cmd().(InboxApprovalRepliedMsg)
			if !ok || !result.Applied || result.RequestID != a.RequestID {
				t.Fatalf("Unexpected first reply: %+v", result)
			}
			remove := func() {
				a.Closed = session.AttentionClosedAnswered
				m.applyInboxEvents(InboxEventsMsg{Events: []InboxEvent{{Action: session.AttentionClosed, Item: &a}}})
				m.cockpitRows()
			}
			if tc.closeFirst {
				remove()
			}
			m.applyInboxApprovalReplied(result)
			if !tc.closeFirst {
				remove()
			}
			if tc.advance {
				if it, ok := m.cockpitHeldItem(); !ok || it.RequestID != b.RequestID {
					t.Fatalf("Expected second approval, got %q", it.RequestID)
				}
				return
			}
			if tc.closeFirst {
				later := heldApproval("late", "r4", session.ApprovalOnce)
				m.applyInboxEvents(opened(later))
			}
			for range 2 {
				m.cockpitTouch()
				m.renderInbox()
				settleShown(m)
				if r, ok := m.cockpitSelected(); ok || m.Inbox.ck.idx != at {
					t.Errorf("Cursor moved to %q at %d", r.key, m.Inbox.ck.idx)
				}
				if cmd, handled := m.CockpitAnswerLetter("a"); cmd != nil || handled {
					t.Fatal("A second answer key reached another approval")
				}
				if cmd := m.InboxNumber(1); cmd != nil || m.InboxConfirmOpen() || len(daemon.replies()) != 1 {
					t.Fatal("The unanswered prompt accepted a second key")
				}
				if it, ok := m.inboxSelected(); ok {
					t.Fatalf("Inbox selected %q", it.RequestID)
				}
			}
			if tc.closeFirst {
				if !m.CockpitNextNeeds() {
					t.Fatal("Next needs skipped the remaining approvals")
				}
			} else {
				m.CockpitMove(1)
			}
			if it, ok := m.cockpitHeldItem(); !ok || it.RequestID != b.RequestID {
				t.Fatal("Explicit movement did not select the remaining approval")
			}
			m.CockpitMove(1)
			if it, ok := m.cockpitHeldItem(); !ok || it.RequestID != c.RequestID {
				t.Fatal("Down skipped the next approval")
			}
		})
	}
}
