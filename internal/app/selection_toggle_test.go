package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestReturnInboxSnoozed(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 48, 15
	a := item("a", session.AttentionNotice, "here", "w1", "Ash is ready", 1)
	b := item("b", session.AttentionNotice, "here", "w2", "Birch is ready", 2)
	a.Name, b.Name = "Ash", "Birch"
	b.SnoozedUntil = time.Now().Add(time.Hour).UnixNano()
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b}})
	m.OpenInboxOn(a.ID)
	for _, show := range []bool{false, true, false, true} {
		if show != m.Inbox.life.ShowSnoozed {
			m.InboxToggleSnoozed()
		}
		frame, _, _ := m.renderInbox()
		visible := strings.Contains(ansi.Strip(frame), "Birch")
		it, _ := m.inboxSelected()
		t.Logf("show=%t visible=%t key=%q target=%q", show, visible, m.Inbox.ck.key, it.ID)
		if visible != show || it.ID != a.ID {
			t.Error("stale rows after toggling snoozed items")
		}
	}
}
