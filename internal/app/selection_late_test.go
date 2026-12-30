package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestReturnInboxLateListing(t *testing.T) {
	a := item("a", session.AttentionNotice, "here", "w1", "Ready", 1)
	b := item("b", session.AttentionNotice, "here", "w2", "Ready", 2)
	c := item("c", session.AttentionNotice, "here", "w3", "Ready", 3)
	a.Name, b.Name, c.Name = "Ash", "Birch", "Cedar"
	for _, choice := range []string{"wait", "down", "click", "reopen"} {
		t.Run(choice, func(t *testing.T) {
			m := inboxOS(t, zeroSettle())
			m.Width, m.Height = 108, 26
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b}})
			m.OpenInboxOn(c.ID)
			m.renderInbox()
			want := c.ID
			switch choice {
			case "reopen":
				m.OpenInbox("")
				want = a.ID
			case "down":
				m.CockpitMove(1)
				want = b.ID
			case "click":
				for _, h := range m.Inbox.ck.hits {
					if h.kind == ckHitRow && h.key == "i:"+b.ID {
						if cmd, ok := m.CockpitClick(h.x0+3, h.y0); !ok || cmd != nil {
							t.Fatal("unexpected click result")
						}
						break
					}
				}
				want = b.ID
			}
			before, _ := m.inboxSelected()
			if choice != "wait" && before.ID != want {
				t.Fatalf("before refresh got %q, want %q", before.ID, want)
			}
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b, c}})
			m.CockpitSync()
			after, _ := m.inboxSelected()
			m.renderInbox()
			t.Logf("before=%q after=%q cursor=%q", before.ID, after.ID, m.Inbox.ck.key)
			if after.ID != want {
				t.Errorf("late listing selected %q, want %q", after.ID, want)
			}
		})
	}
}
