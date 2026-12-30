package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestInboxMarkUsesDrawnOffers(t *testing.T) {
	offer := func(id string) session.AttentionItem {
		it := item(id, session.AttentionResume, "here", id, "", 1)
		it.Name, it.Batch, it.Ended = id, "set", "finished"
		return it
	}
	a, b, c := offer("Ash"), offer("Birch"), offer("Cedar")
	for _, tc := range []struct {
		key   string
		after []session.AttentionItem
		want  int
	}{
		{"b:set", []session.AttentionItem{a, c}, 0},
		{"i:Birch", []session.AttentionItem{a, c}, 0},
		{"b:set", []session.AttentionItem{a, b}, 2},
	} {
		m := inboxOS(t, zeroSettle())
		m.Width, m.Height = 108, 26
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b}})
		m.OpenInboxOn(a.ID)
		m.renderInbox()
		var hit ckHit
		for _, h := range m.Inbox.ck.hits {
			if h.kind == ckHitMark && h.key == tc.key {
				hit = h
				break
			}
		}
		if hit.key == "" {
			t.Fatal("Missing mark for", tc.key)
		}
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: tc.after})
		m.CockpitClick(hit.x0, hit.y0)
		if m.InboxAgentsMarks() != tc.want {
			t.Errorf("Click on %s marked %v, want %d marks", tc.key, m.Inbox.agents.marks, tc.want)
		}
	}
}
