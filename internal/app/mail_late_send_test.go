package app

import "testing"

func TestMailLateSendPreservesNextDraft(t *testing.T) {
	m := mailOS(t)
	m.OpenAgentMail()
	if !m.AgentMailStartNew() || !m.AgentMailPick() {
		t.Fatal("first draft did not open")
	}
	m.AgentMailType("first")
	if m.AgentMailSendReply() == nil {
		t.Fatal("no send command")
	}
	m.CloseAgentMail()
	m.OpenAgentMail()
	if !m.AgentMailStartNew() || !m.AgentMailPick() {
		t.Fatal("second draft did not open")
	}
	m.AgentMailType("second")
	next := m.AgentMail.Comp
	m.applyAgentMailSent(AgentMailSentMsg{New: true})
	if !m.AgentMail.Composing || m.AgentMail.Comp != next || next.Empty() {
		t.Fatal("late confirmation cleared the second draft")
	}
}
func TestMailConfirmationKeepsEditsDuringSend(t *testing.T) {
	m := mailOS(t)
	m.OpenAgentMail()
	if !m.AgentMailStartNew() || !m.AgentMailPick() {
		t.Fatal("draft did not open")
	}
	m.AgentMailType("first")
	if m.AgentMailSendReply() == nil {
		t.Fatal("no send command")
	}
	m.AgentMailType(" and more")
	m.applyAgentMailSent(AgentMailSentMsg{New: true})
	if m.AgentMail.Comp == nil || m.AgentMail.Comp.Text() != "first and more" || m.AgentMail.Sending || m.AgentMail.Error == "" {
		t.Fatal("send confirmation erased unsent edits or left them unexplained")
	}
}
