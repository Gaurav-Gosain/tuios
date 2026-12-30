package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestReturnInboxBatch(t *testing.T) {
	row := func(id string) session.AttentionItem {
		it := item(id, session.AttentionResume, "here", "w"+id, "", 10)
		it.Batch, it.Name, it.Ended = "work", id, "finished"
		return it
	}
	a, b, c := row("Ash"), row("Birch"), row("Cedar")
	for _, tc := range []struct {
		name  string
		after []session.AttentionItem
		keep  bool
	}{
		{"reorder", []session.AttentionItem{b, a}, true},
		{"substitute", []session.AttentionItem{a, c}, false},
		{"grow", []session.AttentionItem{a, b, c}, false},
		{"collapse", []session.AttentionItem{b}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := inboxOS(t, zeroSettle())
			m.Width, m.Height = 80, 22
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b}})
			m.OpenInbox("")
			if !m.cockpitSelectKey("b:work") {
				t.Fatal("missing group")
			}
			m.renderInbox()
			ids := func() string {
				var names []string
				for _, it := range m.selectedBatch() {
					names = append(names, it.ID)
				}
				return strings.Join(names, ",")
			}
			before := ids()
			if before != "Ash,Birch" {
				t.Fatal(before)
			}
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: tc.after})
			m.CockpitSync()
			it, ok := m.inboxSelected()
			after := ids()
			frame, _, _ := m.renderInbox()
			t.Logf("before=%s after=%q key=%q target=%q", before, after, m.Inbox.ck.key, it.ID)
			if tc.keep {
				if before != after || it.ID != a.ID {
					t.Error("lost the same group")
				}
				return
			}
			if ok || after != "" || !strings.Contains(ansi.Strip(frame), "Choose a row") {
				t.Error("the changed group needs a new choice")
			}
			m.CockpitMove(1)
			if _, ok := m.inboxSelected(); !ok {
				t.Error("explicit movement did not pick a row")
			}
		})
	}
}
