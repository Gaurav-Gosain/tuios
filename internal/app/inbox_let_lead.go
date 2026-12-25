package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (m *OS) inboxOffersLead(it session.AttentionItem) bool {
	return it.LeadOffer != "" && it.Host == "" && it.Parent != nil && it.Kind == session.AttentionApproval
}

func (m *OS) inboxHandsLead(it session.AttentionItem) string {
	if it.Host != "" || it.Parent == nil || it.RequestID != "" || it.WithParentUntil != 0 || it.Stale || m.inboxOffersLead(it) {
		return ""
	}
	pk := m.inboxPanePrompt(it)
	if pk == nil || !pk.Found || !pk.Answerable || pk.PromptID == "" {
		return ""
	}
	return pk.Lead
}

func inboxPromptLines(pk *session.PromptPeek, width int) []string {
	const most = 5
	if pk == nil {
		return nil
	}
	var out []string
	for _, line := range pk.Lines {
		if slices.ContainsFunc(pk.Options, func(o harness.Option) bool {
			return o.Label != "" && strings.Contains(line, strconv.Itoa(o.N)+". "+o.Label)
		}) {
			break
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, wrapPlain(printableTitle(line), width)...)
	}
	if len(out) > most {
		out = append(out[:most-1], chromekit.Ellipsis())
	}
	return out
}

// InboxLetLead lets the agent that started the selected child answer. On a
// start-up prompt that is all of them from now on, with set-lead-answers. On
// any other prompt it is that one prompt, with let-lead-answer. Both take this
// client's attach nonce.
func (m *OS) InboxLetLead() tea.Cmd {
	it, ok := m.inboxSelected()
	if !ok {
		return nil
	}
	if m.refuseThere(&it) {
		return nil
	}
	one := m.inboxHandsLead(it)
	if one == "" && !m.inboxOffersLead(it) {
		m.ShowNotification(m.inboxKeyOr(config.ActionInboxLetLead, "Y")+" lets a lead agent answer a prompt of an agent that it started. No lead can answer this item.", "info", m.Settings.NotificationDuration)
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
	if one != "" {
		params := map[string]any{
			"session": it.Session, "window": it.Window, "prompt_id": m.inboxPanePrompt(it).PromptID, "human_nonce": nonce,
		}
		return func() tea.Msg {
			_, err := call("let-lead-answer", params, 5*time.Second)
			return InboxLeadLetMsg{Lead: one, Agent: inboxWho(it), Err: err}
		}
	}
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
	// Agent is set when the lead got one prompt: the agent that shows it.
	Agent string
	Err   error
}

func (m *OS) applyInboxLeadLet(msg InboxLeadLetMsg) tea.Cmd {
	if msg.Err != nil && msg.Agent != "" {
		m.Inbox.approvals.question = inboxQuestionView{}
		m.ShowNotification("The lead cannot answer this one: "+inboxActErr(msg.Err, m.AttachedHost), "error", m.Settings.NotificationDuration*2)
		return m.InboxQuestionFetch()
	}
	if msg.Err != nil {
		m.ShowNotification("The lead may not answer yet: "+inboxActErr(msg.Err, m.AttachedHost), "error", m.Settings.NotificationDuration*2)
		return nil
	}
	if msg.Agent != "" {
		m.ShowNotification(session.QuotedAgentName(msg.Lead, 18)+" now answers this one prompt of "+session.QuotedAgentName(msg.Agent, 18)+".", "success", m.Settings.NotificationDuration)
		return nil
	}
	id := msg.Window
	if len(id) > 8 {
		id = id[:8]
	}
	m.ShowNotification(session.QuotedAgentName(msg.Lead, 18)+" now answers the start-up prompts of its agents. To stop it, run tuios set-lead-answers -w "+id+" --allow none", "success", m.Settings.NotificationDuration*2)
	return nil
}
