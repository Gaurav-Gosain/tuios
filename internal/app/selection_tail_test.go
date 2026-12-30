package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestReturnInboxNarrowTail(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 40, 12
	var rows []session.AttentionItem
	for i, name := range []string{"Ash", "Birch", "Cedar", "Elm", "Fir", "Lime", "Maple", "Oak", "Pine", "Willow"} {
		it := item(name, session.AttentionNotice, "here", "w"+name, "Ready", int64(i+1))
		it.Name = name
		rows = append(rows, it)
	}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: rows})
	m.OpenInboxOn("Ash")
	m.renderInbox()
	m.OpenInboxOn("Willow")
	check := func(stage string) {
		t.Helper()
		m.renderInbox()
		m.CockpitSync()
		it, _ := m.inboxSelected()
		visible := false
		for _, h := range m.Inbox.ck.hits {
			if h.kind == ckHitRow && h.key == "i:Willow" {
				visible = true
			}
		}
		t.Logf("%s: selected=%q visible=%v pending=%q", stage, it.ID, visible, m.Inbox.ck.pending)
		if it.ID != "Willow" || !visible {
			t.Error("the requested item is under the fold")
		}
	}
	check("reopen")
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: rows[1:]})
	check("refresh")
	m.Width, m.Height = 108, 30
	check("wide")
	m.Width, m.Height = 32, 10
	check("small")
}
