package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"testing"
)

func TestMailReloadKeepsNewerReceipts(t *testing.T) {
	m := mailOS(t)
	old := mail(7, "win", "agent", session.AgentInboxHuman, "human", "test", "hello")
	m.AgentMail.Messages = []session.AgentMessage{old}
	m.AgentMail.Loading = true
	m.noteAgentMail(session.AgentMailPayload{ReadIDs: []uint64{7}, ReadAt: 10})
	m.noteAgentMail(session.AgentMailPayload{SeenIDs: []uint64{7}, SeenAt: 11})
	m.applyAgentMailLoaded(AgentMailLoadedMsg{Messages: []session.AgentMessage{old}})
	got := m.AgentMail.Messages[0]
	if got.ReadAt != 10 || got.SeenAt != 11 {
		t.Fatalf("receipts rolled back to read %d seen %d", got.ReadAt, got.SeenAt)
	}
}
