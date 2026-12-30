package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestReturnInboxMissing(t *testing.T) {
	a := item("a", session.AttentionNotice, "here", "w1", "Ready", 1)
	b := item("b", session.AttentionNotice, "here", "w2", "Ready", 2)
	c := item("c", session.AttentionNotice, "here", "w1", "Ready", 3)
	a.Name, b.Name, c.Name = "Ash", "Birch", "Ash"
	for _, tc := range []string{"closed", "replaced", "empty", "cancel", "rapid"} {
		t.Run(tc, func(t *testing.T) {
			m := inboxOS(t, zeroSettle())
			m.Width, m.Height = 40, 12
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b}})
			m.OpenInboxOn(a.ID)
			m.renderInbox()
			switch tc {
			case "closed":
				m.applyInboxEvents(InboxEventsMsg{Events: []InboxEvent{{Action: session.AttentionClosed, Item: &a}}})
			case "replaced":
				m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{c, b}})
			case "empty":
				m.applyInboxSnapshot(InboxSnapshotMsg{})
				m.renderInbox()
				m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{b}})
			case "rapid":
				m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{b}})
				m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{b, c}})
			case "cancel":
				m.Inbox.life.pickFor = a.ID
				m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{b}})
				if m.InboxSnoozeKey("esc") != nil || m.InboxSnoozePicking() {
					t.Fatal("picker did not cancel")
				}
			}
			old, _ := m.inboxSelected()
			m.CockpitSync()
			next, _ := m.inboxSelected()
			frame, _, _ := m.renderInbox()
			if old.ID != "" || next.ID != "" || !strings.Contains(ansi.Strip(frame), "Choose a row") {
				t.Errorf("removed %s, before sync %q, after sync %q, cursor %q", a.ID, old.ID, next.ID, m.Inbox.ck.key)
			}
			m.CockpitMove(1)
			if it, _ := m.inboxSelected(); it.ID != b.ID {
				t.Errorf("first move got %q, want Birch", it.ID)
			}
		})
	}
}
