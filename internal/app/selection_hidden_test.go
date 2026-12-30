package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestReturnInboxHiddenLink(t *testing.T) {
	a := item("a", session.AttentionNotice, "here", "w1", "Ready", 1)
	b := item("b", session.AttentionNotice, "here", "w2", "Ready", 2)
	a.Name, b.Name = "Ash", "Birch"
	b.SnoozedUntil = time.Now().Add(time.Hour).UnixNano()
	for _, folded := range []bool{true, false} {
		m := inboxOS(t, zeroSettle())
		m.Width, m.Height = 40, 12
		m.Inbox.life.ShowSnoozed = folded
		m.Inbox.ck.foldSet[ckSnoozed], m.Inbox.ck.folded[ckSnoozed] = true, folded
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b}})
		m.OpenInboxOn(b.ID)
		frame, _, _ := m.renderInbox()
		m.CockpitSync()
		it, ok := m.inboxSelected()
		t.Logf("folded=%v target=%q cursor=%q pending=%q", folded, it.ID, m.Inbox.ck.key, m.Inbox.ck.pending)
		if ok || !strings.Contains(ansi.Strip(frame), "Choose a row") {
			t.Error("a hidden link needs a new choice")
		}
		if folded {
			m.Inbox.ck.folded[ckSnoozed] = false
			m.cockpitTouchRows()
		} else {
			m.InboxToggleSnoozed()
		}
		m.renderInbox()
		m.CockpitSync()
		if it, _ := m.inboxSelected(); it.ID != b.ID {
			t.Errorf("unhiding selected %q, want Birch", it.ID)
		}
	}
}
