package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestSingleQuestionChoices(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{askItem("1", "here", "w-1", "unit", "smoke")}})
	m.OpenInbox("")
	_, _, _ = m.renderInbox()
	settleShown(m)
	m.cockpitSettleHold(m.Inbox.ck.holdUntil)
	out, _, _ := m.renderInbox()
	plain := ansi.Strip(out)
	for _, choice := range []string{"1  unit", "2  smoke"} {
		if strings.Count(plain, choice) != 1 {
			t.Fatalf("expected one %q in %s", choice, plain)
		}
	}
}
