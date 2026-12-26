package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestAttachQuestionHint(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Inbox.Live = false
	msg := InboxSnapshotMsg{Items: []session.AttentionItem{askItem("1", "here", "w-1", "yes", "no")}}
	m.applyInboxSnapshot(msg)
	if got := lastNote(m); m.ShowInbox || !strings.Contains(got, "Inbox") || !strings.Contains(got, m.pressFor("prefix_inbox", "")) {
		t.Fatalf("missing Inbox shortcut on attach: %q", got)
	}
	n := len(m.Notifications)
	m.applyInboxSnapshot(msg)
	if len(m.Notifications) != n {
		t.Fatal("snapshot repeated the hint")
	}
}
