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
	seq, gen        uint64
	answeredID      string
	retries         int
	loading         bool
	peek            *session.PromptPeek
}

// InboxQuestionPeekMsg is a peek-prompt reply for the question view.
type InboxQuestionPeekMsg struct {
	ItemID, Summary string
	Seq, Gen        uint64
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

// InboxQuestionFetch reads the selected prompt when the item or its sequence changes.
func (m *OS) InboxQuestionFetch() tea.Cmd {
	return m.inboxQuestionFetch(false)
}

func (m *OS) inboxQuestionFetch(retry bool) tea.Cmd {
	if !m.ShowInbox || m.Inbox.Peek != nil || m.Inbox.ck.mp.on {
		return nil
	}
	qv := &m.Inbox.approvals.question
	ck := &m.Inbox.ck
	follow := ck.stay.pane || ck.akey != "" && ck.key == "a:"+ck.akey
	if follow || qv.answeredID != "" && ck.key != "i:"+m.Inbox.SelectedID {
		m.cockpitSync()
	}
	it, ok := m.inboxSelected()
	if !ok || !inboxAsksInPane(it) || m.DaemonClient == nil && m.Inbox.call == nil {
		return nil
	}
	same := qv.itemID == it.ID && qv.summary == it.Summary && qv.until == it.WithParentUntil
	if same && qv.seq == it.Seq {
		if !retry || qv.loading {
			return nil
		}
		qv.retries++
	} else {
		var shown *session.PromptPeek
		if pk := qv.peek; same && pk != nil && !directMenu(pk) && pk.Kind == harness.PromptKindApproval {
			shown = &session.PromptPeek{PromptID: pk.PromptID, Found: pk.Found, Lines: pk.Lines}
		}
		*qv = inboxQuestionView{
			itemID: it.ID, summary: it.Summary, until: it.WithParentUntil, seq: it.Seq,
			peek: shown, answeredID: qv.answeredID,
		}
	}
	m.Inbox.peekGen++
	qv.gen, qv.loading = m.Inbox.peekGen, true
	msg := InboxQuestionPeekMsg{ItemID: it.ID, Summary: it.Summary, Seq: it.Seq, Gen: qv.gen}
	call := m.callerOn(it.Host)
	params := map[string]any{"session": it.Session, "window": it.Window}
	return func() tea.Msg {
		res := msg
		raw, err := call("peek-prompt", params, inboxPeekTimeout)
		if err == nil {
			res.Peek = &session.PromptPeek{}
			err = jsonx.Unmarshal(raw, res.Peek)
		}
		res.Err = err
		return res
	}
}

const (
	inboxQuestionRetry = 500 * time.Millisecond
	inboxRedrawRetries = 3
)

type inboxQuestionRetryMsg uint64

func (m *OS) applyInboxQuestionPeek(msg InboxQuestionPeekMsg) tea.Cmd {
	qv := &m.Inbox.approvals.question
	if !qv.loading || msg.Gen != qv.gen || qv.itemID != msg.ItemID || qv.summary != msg.Summary || msg.Seq != qv.seq {
		return nil
	}
	m.cockpitTouch()
	qv.loading = false
	pk := msg.Peek
	answered := pk != nil && qv.answeredID != "" && pk.PromptID == qv.answeredID
	if msg.Err != nil || answered && qv.retries < inboxRedrawRetries {
		pk = &session.PromptPeek{}
	}
	qv.peek = pk
	if pk != nil && pk.Found {
		if pk.Partial && directMenu(pk) {
			pk.Detail = append(pk.Detail, partialPromptWords)
		}
		if !pk.Partial && len(pk.Actions) > 0 && (pk.Harness != "antigravity" || directMenu(pk)) {
			return nil
		}
	}
	hadChoices := msg.Peek != nil && (len(msg.Peek.Options) > 0 || len(msg.Peek.Actions) > 0)
	if qv.retries >= inboxRedrawRetries && (msg.Err != nil || hadChoices) {
		return nil
	}
	gen := qv.gen
	return tea.Tick(inboxQuestionRetry, func(time.Time) tea.Msg { return inboxQuestionRetryMsg(gen) })
}

func (m *OS) applyInboxQuestionRetry(msg inboxQuestionRetryMsg) tea.Cmd {
	if m.Inbox.approvals.question.gen != uint64(msg) {
		return nil
	}
	return m.inboxQuestionFetch(true)
}

//go:noinline
func (m *OS) inboxPanePrompt(it session.AttentionItem) *session.PromptPeek {
	qv := &m.Inbox.approvals.question
	if !inboxAsksInPane(it) || qv.itemID != it.ID || qv.summary != it.Summary || qv.seq != it.Seq || qv.until != it.WithParentUntil {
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
