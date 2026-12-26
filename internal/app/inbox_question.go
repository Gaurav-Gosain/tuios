package app

import (
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type inboxQuestionView struct {
	itemID, summary string
	until           int64
	seq             uint64
	loading         bool
	peek            *session.PromptPeek
	err             string
}

// InboxQuestionPeekMsg is a peek-prompt reply for the question view.
type InboxQuestionPeekMsg struct {
	ItemID, Summary string
	Seq             uint64
	Peek            *session.PromptPeek
	Err             error
}

const partialPromptWords = "This text can be incomplete. Open the pane to read all of it."

func (m *OS) inboxPartialPrompt(it session.AttentionItem) bool {
	pk := m.inboxPanePrompt(it)
	return pk != nil && pk.Found && pk.Partial
}

func inboxAsksInPane(it session.AttentionItem) bool {
	return inboxPeekable(it) && it.RequestID == ""
}

// InboxQuestionFetch reads the prompt of the question under the cursor, once
// per item and question.
func (m *OS) InboxQuestionFetch() tea.Cmd {
	if !m.ShowInbox || m.Inbox.Peek != nil || m.Inbox.ck.mp.on {
		return nil
	}
	it, ok := m.inboxSelected()
	if !ok || !inboxAsksInPane(it) {
		return nil
	}
	qv := &m.Inbox.approvals.question
	if qv.itemID == it.ID && qv.summary == it.Summary && qv.until == it.WithParentUntil && qv.seq == it.Seq {
		return nil
	}
	if m.DaemonClient == nil && m.Inbox.call == nil {
		return nil
	}
	var shown *session.PromptPeek
	if qv.itemID == it.ID && qv.summary == it.Summary && qv.until == it.WithParentUntil {
		shown = qv.peek
	}
	*qv = inboxQuestionView{itemID: it.ID, summary: it.Summary, until: it.WithParentUntil, seq: it.Seq, loading: true, peek: shown}
	call, id, sum, seq := m.callerOn(it.Host), it.ID, it.Summary, it.Seq
	params := map[string]any{"session": it.Session, "window": it.Window}
	return func() tea.Msg {
		raw, err := call("peek-prompt", params, inboxPeekTimeout)
		if err != nil {
			return InboxQuestionPeekMsg{ItemID: id, Summary: sum, Seq: seq, Err: err}
		}
		var pk session.PromptPeek
		if err := jsonx.Unmarshal(raw, &pk); err != nil {
			return InboxQuestionPeekMsg{ItemID: id, Summary: sum, Seq: seq, Err: err}
		}
		return InboxQuestionPeekMsg{ItemID: id, Summary: sum, Seq: seq, Peek: &pk}
	}
}

const inboxQuestionRetry = 500 * time.Millisecond

type inboxQuestionRetryMsg struct{ itemID, summary string }

func (m *OS) applyInboxQuestionPeek(msg InboxQuestionPeekMsg) tea.Cmd {
	qv := &m.Inbox.approvals.question
	if qv.itemID != msg.ItemID || qv.summary != msg.Summary || msg.Seq != qv.seq {
		return nil
	}
	m.cockpitTouch()
	qv.loading = false
	if msg.Err != nil {
		qv.err = msg.Err.Error()
		qv.peek = &session.PromptPeek{}
		return nil
	}
	qv.peek = msg.Peek
	if msg.Peek != nil && msg.Peek.Partial && directMenu(msg.Peek) {
		msg.Peek.Detail = append(msg.Peek.Detail, partialPromptWords)
	}
	if msg.Peek != nil && msg.Peek.Found && (len(msg.Peek.Options) > 0 || len(msg.Peek.Actions) > 0) {
		return nil
	}
	id, sum := msg.ItemID, msg.Summary
	return tea.Tick(inboxQuestionRetry, func(time.Time) tea.Msg { return inboxQuestionRetryMsg{itemID: id, summary: sum} })
}

func (m *OS) applyInboxQuestionRetry(msg inboxQuestionRetryMsg) tea.Cmd {
	qv := &m.Inbox.approvals.question
	if qv.itemID != msg.itemID || qv.summary != msg.summary || qv.loading {
		return nil
	}
	if qv.peek != nil && qv.peek.Found && (len(qv.peek.Options) > 0 || len(qv.peek.Actions) > 0) {
		return nil
	}
	*qv = inboxQuestionView{}
	return m.InboxQuestionFetch()
}

//go:noinline
func (m *OS) inboxPanePrompt(it session.AttentionItem) *session.PromptPeek {
	qv := &m.Inbox.approvals.question
	if !inboxAsksInPane(it) || qv.itemID != it.ID || qv.summary != it.Summary || qv.peek == nil {
		return nil
	}
	return qv.peek
}

func (m *OS) inboxQuestionOptions(it session.AttentionItem) []harness.Option {
	pk := m.inboxPanePrompt(it)
	if pk == nil || !pk.Found || (it.Kind != session.AttentionQuestion && pk.Kind != harness.PromptKindQuestion) || !pk.Offers(harness.ActionChoose) {
		return nil
	}
	return pk.Options
}

func (m *OS) inboxQuestionChoose(it session.AttentionItem, n int) (tea.Cmd, bool) {
	opts := m.inboxQuestionOptions(it)
	if opts == nil {
		if inboxAsksInPane(it) && it.Kind == session.AttentionQuestion {
			m.ShowNotification("The options of this question are not read yet. Space reads the prompt", "info", m.Settings.NotificationDuration)
			return nil, true
		}
		return nil, false
	}
	found := false
	for _, o := range opts {
		if o.N == n {
			found = true
		}
	}
	if !found {
		m.ShowNotification("No option "+strconv.Itoa(n)+" is on the screen", "warning", m.Settings.NotificationDuration)
		return nil, true
	}
	if m.inboxMenuBlocked(it) || m.refuseRemoteAnswer("An answer") {
		return nil, true
	}
	m.Inbox.peekGen++
	m.Inbox.Peek = &inboxPeek{Item: it, Peek: m.Inbox.approvals.question.peek, gen: m.Inbox.peekGen}
	m.cockpitTouch()
	return m.InboxPeekKey(harness.ActionChoose, strconv.Itoa(n)), true
}

func directMenu(pk *session.PromptPeek) bool {
	return pk != nil && pk.Found && (pk.Offers(harness.ActionSkip) || pk.Harness == "antigravity" && (pk.Offers(harness.ActionText) || len(pk.Detail) > 0 && pk.Offers(harness.ActionApprove)))
}

func (m *OS) inboxMenuKey(it session.AttentionItem, key string) (tea.Cmd, bool) {
	pk := m.inboxPanePrompt(it)
	if !directMenu(pk) {
		return nil, false
	}
	action := map[string]string{"a": harness.ActionApprove, "A": harness.ActionApproveAlways, "X": harness.ActionDeny, "R": harness.ActionText}[key]
	if key == "X" && pk.Offers(harness.ActionSkip) {
		action = harness.ActionSkip
	}
	if !pk.Offers(action) {
		return nil, false
	}
	if m.inboxMenuBlocked(it) || m.refuseRemoteAnswer("An answer") {
		return nil, true
	}
	m.Inbox.peekGen++
	m.Inbox.Peek = &inboxPeek{Item: it, Peek: pk, gen: m.Inbox.peekGen}
	m.cockpitTouch()
	if action == harness.ActionText {
		m.InboxPeekStartText()
		return nil, true
	}
	return m.InboxAnswer(action, ""), true
}

func (m *OS) InboxPeekKey(action, value string) tea.Cmd {
	if p := m.Inbox.Peek; p != nil && directMenu(p.Peek) {
		if action == harness.ActionDeny && p.Peek.Offers(harness.ActionSkip) {
			action = harness.ActionSkip
		}
		return m.InboxAnswer(action, value)
	}
	m.InboxPeekAsk(action, value)
	return nil
}

func (m *OS) inboxMenuBlocked(it session.AttentionItem) bool {
	if !directMenu(m.inboxPanePrompt(it)) {
		return false
	}
	if m.inboxCut(it) {
		m.ShowNotification("Open the pane to answer", "warning", m.Settings.NotificationDuration)
		return true
	}
	return m.inboxTypingRefused(it)
}
