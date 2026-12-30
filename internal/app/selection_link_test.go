package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestInboxClosedLinkDoesNotPickNeighbor(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 108, 26
	a := item("Ash", session.AttentionNotice, "here", "a", "Ready", 1)
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a}})
	m.OpenInboxOn("Birch")
	m.renderInbox()
	m.CockpitSync()
	if it, ok := m.inboxSelected(); ok {
		t.Errorf("A link to Birch selected %q instead", it.ID)
	}
}
