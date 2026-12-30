package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestMapNumbersWithMarkedApproval(t *testing.T) {
	m := crewMapOS(t, 160, 45, crewStar(4))
	held := heldApproval("held", "request", session.ApprovalOnce, session.ApprovalDeny)
	held.Session, held.Window = "s", "agent-2"
	question := askItem("ask", "s", "agent-1", "Ice", "Amber", "Green")
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{held, question}})
	if !m.cockpitSelectKey("i:held") {
		t.Fatal("Missing approval")
	}
	m.InboxAgentsToggleMark()
	if !m.cockpitSelectKey("i:ask") {
		t.Fatal("Missing question")
	}
	frame := crewFrame(m)
	if len(m.bulkHeld()) != 1 {
		t.Fatal("Missing marked approval")
	}
	if strings.Contains(frame, "3  Green") || m.inboxOnScreen(&question) {
		t.Error("The map offers 3 for Green while 3 rejects the marked approval")
	}
	m.InboxAgentsMarkAll()
	m.InboxAgentsMarkAll()
	if m.InboxAgentsMarks() != 0 || !strings.Contains(crewFrame(m), "3  Green") {
		t.Fatal("Missing choice after clearing marks")
	}
}
