package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestAgentReviewKey(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.EffectiveWidth = 80, 80
	m.Height, m.EffectiveHeight = 24, 24
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{item("1", session.AttentionFinished, "here", "w-1", "Changed guide.txt", 1)}})
	m.OpenInbox("")
	text := inboxText(m)
	if !strings.Contains(text, "Ready for review") || !strings.Contains(text, "v review") || !strings.Contains(text, "open pane") {
		t.Errorf("missing key in %q", text)
	}
}
