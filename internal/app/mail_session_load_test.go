package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"testing"
)

func TestMailLoadAfterSwitchCannotRefillMailbox(t *testing.T) {
	m := mailOS(t)
	if m.agentMailLoad() == nil {
		t.Fatal("no load")
	}
	m.resetAgentMail()
	m.applyAgentMailLoaded(AgentMailLoadedMsg{Messages: []session.AgentMessage{{ID: 9, Text: "previous session"}}})
	if len(m.AgentMail.Messages) != 0 {
		t.Fatal("previous mailbox appeared after the switch")
	}
}
