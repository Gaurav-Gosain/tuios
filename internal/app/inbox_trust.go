package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (m *OS) inboxOffersTrust(it session.AttentionItem) bool {
	return it.TrustOffer != nil && it.Host == "" && it.RequestID == "" && it.Kind == session.AttentionApproval
}

func (m *OS) inboxOffersRepoTrust(it session.AttentionItem) bool {
	return m.inboxOffersTrust(it) && it.TrustOffer.Repo != ""
}

func (m *OS) inboxTrustNonce(it session.AttentionItem) string {
	if m.refuseRemoteAnswer("This choice") || !m.inboxCanAct("Trusting a folder") || m.inboxTypingRefused(it) {
		return ""
	}
	if !m.inboxAnswerSettled(it, time.Now()) {
		m.ShowNotification("This prompt just appeared. Read it, then answer", "warning", m.Settings.NotificationDuration)
		return ""
	}
	nonce, _ := m.signedNonce()
	return nonce
}

func (m *OS) inboxTrustFolder(it session.AttentionItem) tea.Cmd {
	nonce := m.inboxTrustNonce(it)
	if nonce == "" {
		return nil
	}
	call := m.inboxActCaller()
	return func() tea.Msg {
		_, err := call("respond", map[string]any{
			"session": it.Session, "window": it.Window, "action": harness.ActionApprove,
			"prompt_id": it.TrustOffer.PromptID, "human_nonce": nonce,
		}, 15*time.Second)
		return InboxTrustedMsg{Name: inboxWho(it), Answered: err == nil, Err: err}
	}
}

// InboxTrustRepo trusts the work folders of the repository that the selected
// agent runs in, and answers its folder trust prompt. It sends trusted-repos
// with this client's attach nonce.
func (m *OS) InboxTrustRepo() tea.Cmd {
	it, ok := m.inboxSelected()
	if !ok {
		return nil
	}
	if !m.inboxOffersRepoTrust(it) {
		m.ShowNotification(m.inboxKeyOr(config.ActionInboxTrustRepo, "E")+" trusts every work folder of a repository, on an agent that asks whether to trust its folder. This item is no such prompt.", "info", m.Settings.NotificationDuration)
		return nil
	}
	nonce := m.inboxTrustNonce(it)
	if nonce == "" {
		return nil
	}
	call := m.inboxActCaller()
	return func() tea.Msg {
		raw, err := call("trusted-repos", map[string]any{
			"action": session.TrustedReposAdd, "session": it.Session, "window": it.Window,
			"repo": it.TrustOffer.Repo, "human_nonce": nonce,
		}, 15*time.Second)
		msg := InboxTrustedMsg{Name: inboxWho(it), Repo: it.TrustOffer.Name, Err: err}
		if err == nil {
			var res struct {
				Answered bool `json:"answered"`
			}
			msg.Err = jsonx.Unmarshal(raw, &res)
			msg.Answered = res.Answered
		}
		return msg
	}
}

// InboxTrustedMsg is the answer to a folder trust prompt from the Inbox. Repo
// is set when the person trusted the whole repository.
type InboxTrustedMsg struct {
	Name     string
	Repo     string
	Answered bool
	Err      error
}

func (m *OS) applyInboxTrusted(msg InboxTrustedMsg) {
	if msg.Err != nil {
		m.ShowNotification("Nothing is trusted yet: "+inboxActErr(msg.Err, m.AttachedHost), "error", m.Settings.NotificationDuration*2)
		return
	}
	if msg.Repo == "" {
		m.ShowNotification(msg.Name+" now trusts its folder.", "success", m.Settings.NotificationDuration)
		return
	}
	text := "Agents now start trusted in every work folder of " + printableTitle(msg.Repo) + ". To change it, open Settings, Daemon, " + trustedReposPageTitle + "."
	if !msg.Answered {
		text += " Answer the prompt that is open now in its pane."
	}
	m.ShowNotification(text, "success", m.Settings.NotificationDuration*2)
}
