package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestInboxNumberAfterFirstResume(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 120, 32
	var offers []session.AttentionItem
	for _, name := range []string{"Ash", "Birch", "Cedar"} {
		it := item(name, session.AttentionResume, "here", name, "", 1)
		it.Name, it.Batch, it.Ended = name, "set", "finished"
		offers = append(offers, it)
	}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: offers})
	m.OpenInbox("")
	if !m.cockpitSelectKey("b:set") {
		t.Fatal("No group")
	}
	frame, _, _ := m.renderInbox()
	if !strings.Contains(ansi.Strip(frame), "2  Birch") {
		t.Fatal(ansi.Strip(frame))
	}
	m.DaemonClient = &session.TUIClient{}
	if m.InboxNumber(1) == nil || !m.Inbox.agents.resuming["Ash"] {
		t.Fatal("Expected Ash")
	}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: offers[1:]})
	m.CockpitSync()
	if m.InboxNumber(2) != nil {
		t.Errorf("The screen shows 2 for Birch. The key resumes %v", m.Inbox.agents.resuming)
	}
	m.renderInbox()
	if m.InboxNumber(2) == nil || !m.Inbox.agents.resuming["Cedar"] {
		t.Error("The new number did not resume Cedar")
	}
}
