package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestReturnInboxOldDismiss(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 108, 26
	a := item("a", session.AttentionNotice, "here", "w1", "Ready", 1)
	b := item("b", session.AttentionNotice, "here", "w2", "Ready", 2)
	a.Name, b.Name = "Ash", "Birch"
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b}})
	m.OpenInboxOn(a.ID)
	m.renderInbox()
	if m.DaemonClient != nil || m.Inbox.call != nil {
		t.Fatal("this test requires a disconnected view")
	}
	for _, h := range m.Inbox.ck.hits {
		if h.kind != ckHitAction || h.action != "dismiss" {
			continue
		}
		if !m.cockpitSelectKey("i:" + b.ID) {
			t.Fatal("missing Birch")
		}
		n := len(m.Notifications)
		cmd, handled := m.CockpitClick(h.x0, h.y0)
		if !handled || cmd != nil {
			t.Fatal("unexpected click result")
		}
		if len(m.Notifications) != n {
			t.Errorf("the old dismiss button reached the new item %q: %s", m.Inbox.SelectedID, lastNote(m))
		}
		m.renderInbox()
		n = len(m.Notifications)
		for _, fresh := range m.Inbox.ck.hits {
			if fresh.kind == ckHitAction && fresh.action == "dismiss" {
				if cmd, ok := m.CockpitClick(fresh.x0, fresh.y0); !ok || cmd != nil || len(m.Notifications) == n {
					t.Error("the current button must reach the disconnected client check")
				}
				return
			}
		}
		t.Fatal("missing current dismiss button")
	}
	t.Fatal("no dismiss button")
}
