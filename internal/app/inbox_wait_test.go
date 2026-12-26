package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestQuestionWaitHint(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{askItem("1", "here", "w-1", "unit", "smoke")}})
	m.OpenInbox("")
	out, _, _ := m.renderInbox()
	plain := ansi.Strip(out)
	if !strings.Contains(plain, "Wait") || !strings.Contains(plain, "smoke") || strings.Contains(plain, "2  smoke") || strings.Contains(plain, "1-2 answer") {
		t.Fatalf("the guard shows the wrong keys: %s", plain)
	}
	settleShown(m)
	m.cockpitSettleHold(m.Inbox.ck.holdUntil)
	out, _, _ = m.renderInbox()
	if !strings.Contains(ansi.Strip(out), "2  smoke") {
		t.Fatal("answer keys stayed hidden")
	}
}
