package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (m *OS) inboxOffersLead(it session.AttentionItem) bool {
	return it.LeadOffer != "" && it.Host == "" && it.Parent != nil && it.Kind == session.AttentionApproval
}

// InboxLetLead lets the agent that started the selected child answer the
// start-up prompts of its own children from now on. It sends
// set-lead-answers with this client's attach nonce.
func (m *OS) InboxLetLead() tea.Cmd {
	it, ok := m.inboxSelected()
	if !ok {
		return nil
	}
	if !m.inboxOffersLead(it) {
		m.ShowNotification(m.inboxKeyOr(config.ActionInboxLetLead, "Y")+" lets a lead agent answer the start-up prompts of the agents it started. This item is no such prompt.", "info", m.Settings.NotificationDuration)
		return nil
	}
	if m.refuseRemoteAnswer("This choice") {
		return nil
	}
	if !m.inboxCanAct("Letting a lead answer") {
		return nil
	}
	nonce := m.inboxNonce()
	if nonce == "" {
		m.ShowNotification(m.noNonceText(), "error", m.Settings.NotificationDuration*2)
		return nil
	}
	call := m.inboxActCaller()
	lead, window := it.LeadOffer, it.Parent.Window
	return func() tea.Msg {
		_, err := call("set-lead-answers", map[string]any{
			"window": window, "allow": []string{session.LeadAnswerStartup}, "add": true, "human_nonce": nonce,
		}, 5*time.Second)
		return InboxLeadLetMsg{Lead: lead, Window: window, Err: err}
	}
}

// InboxLeadLetMsg is the answer to InboxLetLead.
type InboxLeadLetMsg struct {
	Lead   string
	Window string
	Err    error
}

func (m *OS) applyInboxLeadLet(msg InboxLeadLetMsg) {
	if msg.Err != nil {
		m.ShowNotification("The lead may not answer yet: "+inboxActErr(msg.Err, m.AttachedHost), "error", m.Settings.NotificationDuration*2)
		return
	}
	id := msg.Window
	if len(id) > 8 {
		id = id[:8]
	}
	m.ShowNotification(printableTitle(msg.Lead)+" now answers the start-up prompts of its agents. To stop it, run tuios set-lead-answers -w "+id+" --allow none", "success", m.Settings.NotificationDuration*2)
}
