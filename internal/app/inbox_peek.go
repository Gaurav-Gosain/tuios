package app

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const inboxPeekTimeout = 5 * time.Second

const (
	inboxRespondWait    = 5000
	inboxRespondTimeout = 15 * time.Second
)

type inboxPeek struct {
	Item         session.AttentionItem
	Loading      bool
	LoadingSince time.Time
	Peek         *session.PromptPeek
	Sending      bool
	Err          string
	Note         string
	Composing    bool
	Answer       *composer.Model
	gen          uint64
	footerHints  []overlay.Hint
}

// InboxPeekMsg is a peek-prompt reply.
type InboxPeekMsg struct {
	Gen  uint64
	Peek *session.PromptPeek
	Err  error
}

// InboxRespondedMsg is a respond reply.
type InboxRespondedMsg struct {
	Gen    uint64
	Action string
	Res    *session.PromptResponse
	Err    error
}

type inboxVerbCall func(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error)

func (m *OS) inboxCaller() inboxVerbCall {
	if m.Inbox.call != nil {
		return m.Inbox.call
	}
	build := ""
	if m.DaemonClient != nil {
		build = m.DaemonClient.ClientVersion()
	}
	return func(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
		client, err := session.DialVerbClientAs(build)
		if err != nil {
			return nil, err
		}
		defer func() { _ = client.Close() }()
		return client.CallWithTimeout(verb, params, timeout)
	}
}

// SetInboxVerbCaller replaces how the peek reaches the daemon and where it
// reads the attach nonce from. Tests use it; nil for either restores the
// default.
func (m *OS) SetInboxVerbCaller(call func(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error), nonce func() string) {
	m.Inbox.call, m.Inbox.nonce = call, nonce
}

func (m *OS) inboxNonce() string {
	if m.notThePersonsKey() {
		return ""
	}
	if m.Inbox.nonce != nil {
		return m.Inbox.nonce()
	}
	if m.DaemonClient == nil {
		return ""
	}
	return m.DaemonClient.HumanNonce()
}

func (m *OS) notThePersonsKey() bool {
	return m.ProcessingRemoteKeys || m.remoteDrove || ((m.pressingTapeKeys || m.tapeDrove) && !m.inRig())
}

var rigClient = os.Getenv("TUIOS_RIG") == "1"

func (m *OS) inRig() bool {
	return rigClient && m.DaemonClient != nil && m.DaemonClient.Rig()
}

func (m *OS) noNonceText() string {
	if m.notThePersonsKey() {
		return "A key that send-keys or a tape typed does not act for you. Only keys from your keyboard do"
	}
	return "This daemon issued no attach nonce, so it cannot tell you from an agent. Update the daemon"
}

func (m *OS) signedNonce() (string, bool) {
	nonce := m.inboxNonce()
	if nonce == "" {
		m.ShowNotification(m.noNonceText(), "error", m.Settings.NotificationDuration*2)
		return "", false
	}
	return nonce, true
}

func (m *OS) tmlNonce() (string, bool) {
	if m.notThePersonsKey() {
		m.ShowNotification("A key that send-keys or a tape typed does not act on a surface for you. A program changes its own surface with tuios tml patch and closes it with tuios tml close", "error", m.Settings.NotificationDuration*2)
		return "", false
	}
	return m.signedNonce()
}

func inboxPeekable(it session.AttentionItem) bool {
	return (it.Kind == session.AttentionApproval || it.Kind == session.AttentionQuestion) && it.Window != ""
}

// InboxPeeking reports whether the peek is open over the Inbox.
func (m *OS) InboxPeeking() bool {
	return m.Inbox.Peek != nil
}

// InboxPeekComposing reports whether the peek's text line is open, where every
// printable key is text.
func (m *OS) InboxPeekComposing() bool {
	return m.Inbox.Peek != nil && m.Inbox.Peek.Composing
}

// InboxPeek opens the peek on the selected item and reads its prompt.
func (m *OS) InboxPeek() tea.Cmd {
	it, ok := m.inboxSelected()
	if !ok {
		return nil
	}
	if !inboxPeekable(it) {
		m.ShowNotification(capitalize(m.inboxKeyOr(config.ActionInboxPeek, "space"))+" reads the prompt of an approval or a question. Enter goes to the pane.", "info", m.Settings.NotificationDuration)
		return nil
	}
	if it.RequestID != "" {
		if inboxIsEdit(it) {
			m.ShowNotification(inboxEditWords, "info", m.Settings.NotificationDuration)
			return nil
		}
		m.ShowNotification("tuios holds this approval: answer it with "+inboxAnswerKeys(it)+", or enter to answer in the pane", "info", m.Settings.NotificationDuration)
		return nil
	}
	if m.DaemonClient == nil && m.Inbox.call == nil {
		m.ShowNotification("Reading a prompt needs a client attached to this machine's daemon", "warning", m.Settings.NotificationDuration)
		return nil
	}
	m.Inbox.peekGen++
	m.Inbox.Peek = &inboxPeek{Item: it, gen: m.Inbox.peekGen}
	return m.inboxPeekRead()
}

func (m *OS) inboxPeekRead() tea.Cmd {
	p := m.Inbox.Peek
	if p == nil {
		return nil
	}
	p.Loading = true
	p.LoadingSince = time.Now()
	p.Err = ""
	call, gen := m.callerOn(p.Item.Host), p.gen
	params := map[string]any{"session": p.Item.Session, "window": p.Item.Window}
	return func() tea.Msg {
		raw, err := call("peek-prompt", params, inboxPeekTimeout)
		if err != nil {
			return InboxPeekMsg{Gen: gen, Err: err}
		}
		var pk session.PromptPeek
		if err := jsonx.Unmarshal(raw, &pk); err != nil {
			return InboxPeekMsg{Gen: gen, Err: err}
		}
		return InboxPeekMsg{Gen: gen, Peek: &pk}
	}
}

// InboxPeekRefresh reads the prompt again, keeping the note.
func (m *OS) InboxPeekRefresh() tea.Cmd {
	if p := m.Inbox.Peek; p != nil && !p.Sending {
		return m.inboxPeekRead()
	}
	return nil
}

// InboxPeekBack closes the peek and shows the list again.
func (m *OS) InboxPeekBack() {
	m.Inbox.Peek = nil
}

// InboxPeekGo closes the Inbox and goes to the peeked pane, for a prompt
// better answered there.
func (m *OS) InboxPeekGo() {
	p := m.Inbox.Peek
	if p == nil {
		return
	}
	it := p.Item
	m.Inbox.Peek = nil
	m.CloseInbox()
	m.inboxJump(it)
}

func (m *OS) applyInboxPeek(msg InboxPeekMsg) {
	p := m.Inbox.Peek
	if p == nil || p.gen != msg.Gen {
		return
	}
	p.Loading = false
	if msg.Err != nil {
		p.Err = "Could not read the prompt: " + msg.Err.Error()
		return
	}
	p.Peek = msg.Peek
}

// InboxAnswer answers the peeked prompt with action, and value for choose and
// text. It refuses, without calling the daemon, what the peek does not offer
// and any key that did not come from the keyboard.
func (m *OS) InboxAnswer(action, value string) tea.Cmd {
	return m.inboxAnswer(action, value, false)
}

func (m *OS) inboxApprovalHidden(p *inboxPeek, action string) bool {
	return p.Item.Kind == session.AttentionApproval && inboxPeekApproves(action) && !m.inboxOnScreen(&p.Item)
}

func (m *OS) inboxAnswer(action, value string, confirmed bool) tea.Cmd {
	p := m.Inbox.Peek
	if p == nil || p.Sending || p.Loading {
		return nil
	}
	if m.ProcessingRemoteKeys || (action == harness.ActionText && p.draftAutomated()) {
		p.Err = "An answer that send-keys typed is not sent: only a key from your keyboard answers a prompt."
		return nil
	}
	pk := p.Peek
	if pk == nil || !pk.Found {
		p.Err = "There is no prompt to answer. r reads the pane again."
		return nil
	}
	if !pk.Offers(action) {
		p.Err = inboxNotOffered(pk, action)
		return nil
	}
	if action == harness.ActionChoose && !inboxHasOption(pk, value) {
		p.Err = "No option " + value + " is on the screen."
		return nil
	}
	if m.inboxApprovalHidden(p, action) {
		p.Err = partialPromptWords
		return nil
	}
	nonce := m.inboxNonce()
	if nonce == "" {
		p.Err = m.noNonceText() + "."
		return nil
	}
	ack, send := m.inboxPeekRiskGate(p, action, value, confirmed)
	if !send {
		return nil
	}
	p.Sending = true
	p.Err, p.Note = "", ""
	params := map[string]any{
		"session":     p.Item.Session,
		"window":      p.Item.Window,
		"action":      action,
		"prompt_id":   pk.PromptID,
		"human_nonce": nonce,
		"timeout":     inboxRespondWait,
	}
	if value != "" {
		params["value"] = value
	}
	if len(ack) > 0 {
		params["risk_ack"] = ack
	}
	call, gen := m.callerOn(p.Item.Host), p.gen
	return func() tea.Msg {
		raw, err := call("respond", params, inboxRespondTimeout)
		if err != nil {
			return InboxRespondedMsg{Gen: gen, Action: action, Err: err}
		}
		var res session.PromptResponse
		if err := jsonx.Unmarshal(raw, &res); err != nil {
			return InboxRespondedMsg{Gen: gen, Action: action, Err: err}
		}
		return InboxRespondedMsg{Gen: gen, Action: action, Res: &res}
	}
}

func inboxNotOffered(pk *session.PromptPeek, action string) string {
	if len(pk.Actions) == 0 {
		why := strings.TrimSpace(pk.Reason)
		if why == "" {
			why = "the harness declares no answers for this prompt"
		}
		return capitalize(why) + ". Enter goes to the pane."
	}
	return "This prompt does not take " + strings.ReplaceAll(action, "_", " ") + ". It takes " + strings.Join(pk.Actions, ", ") + "."
}

func inboxHasOption(pk *session.PromptPeek, value string) bool {
	n, err := strconv.Atoi(value)
	if err != nil {
		return false
	}
	for _, o := range pk.Options {
		if o.N == n {
			return true
		}
	}
	return false
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func inboxAnswerError(err error, host string) string {
	if daemonclient.VerbReplyLost(err) {
		return "The daemon reply was lost. Your answer may have reached the agent. Check the pane before you try again."
	}
	if daemonclient.VerbNotSent(err) {
		return "TUIOS did not send your answer. Check the connection and try again."
	}
	return inboxActErr(err, host)
}

func (m *OS) applyInboxResponded(msg InboxRespondedMsg) tea.Cmd {
	p := m.Inbox.Peek
	if p == nil || p.gen != msg.Gen {
		return nil
	}
	p.Sending = false
	if msg.Err != nil {
		if session.VerbErrCode(msg.Err) == session.ErrVerbPromptChanged {
			p.Note = "The prompt changed before your answer, or another client answered it, so nothing was pressed. This is the prompt now."
			p.Composing, p.Answer = false, nil
			return m.inboxPeekRead()
		}
		p.Err = inboxAnswerError(msg.Err, m.hostOr(p.Item.Host))
		if daemonclient.VerbReplyLost(msg.Err) {
			p.Peek.Actions = nil
			p.Peek.Answerable = false
			p.Composing, p.Answer = false, nil
			m.cockpitTouch()
		}
		return nil
	}
	who := inboxWho(p.Item)
	text := "Sent " + inboxSentWords(msg.Res.Sent) + " to " + who
	if directMenu(p.Peek) {
		switch msg.Action {
		case harness.ActionApprove:
			text = "Allowed once for " + who
		case harness.ActionApproveAlways:
			text = "Allowed matching commands in this chat for " + who
		case harness.ActionDeny:
			text = "Rejected the request from " + who
		case harness.ActionSkip:
			text = "Skipped the question from " + who
		case harness.ActionChoose:
			text = "Chose option " + msg.Res.Sent + " for " + who
		}
	}
	switch msg.Res.SettledBy {
	case "timeout":
		p.Err = "The prompt is still on the screen. Open the pane to answer."
		p.Peek.Actions = nil
		p.Peek.Answerable = false
		m.cockpitTouch()
		return nil
	case "gone":
		text += ". The pane closed"
	case "prompt":
		text += ". The prompt is gone"
	default:
		text += ". The agent is " + sidebarStateWords(msg.Res.State)
	}
	m.Inbox.approvals.question = inboxQuestionView{answeredID: p.Peek.PromptID}
	m.Inbox.Peek = nil
	if msg.Res.SettledBy != "gone" {
		m.cockpitPaneAnswered(p.Item)
	}
	m.ShowNotification(text, "info", m.Settings.NotificationDuration)
	if directMenu(p.Peek) || msg.Res.SettledBy == "prompt" {
		return m.InboxQuestionFetch()
	}
	return nil
}

func inboxSentWords(sent string) string {
	if sent == "text" {
		return "your answer"
	}
	return strconv.Quote(sent)
}

// InboxPeekStartText opens the text line, when the prompt takes one.
func (m *OS) InboxPeekStartText() {
	p := m.Inbox.Peek
	if p == nil || p.Sending {
		return
	}
	if p.Peek == nil || !p.Peek.Offers(harness.ActionText) {
		if p.Peek != nil {
			p.Err = inboxNotOffered(p.Peek, harness.ActionText)
		}
		return
	}
	p.Composing, p.Err = true, ""
	hint := "Type the answer."
	if directMenu(p.Peek) && p.Peek.Kind == harness.PromptKindApproval {
		hint = "Type the reason for rejecting this request."
	}
	p.Answer = newLineEditor(inboxPeekAnswerMax, hint)
	if m.ProcessingRemoteKeys {
		p.Answer.MarkAutomated()
	}
}

const inboxPeekAnswerMax = 4 << 10

func (p *inboxPeek) draftAutomated() bool {
	return p.Answer != nil && p.Answer.Automated()
}

// InboxPeekCancelText closes the text line and drops the draft.
func (m *OS) InboxPeekCancelText() {
	if p := m.Inbox.Peek; p != nil {
		p.Composing, p.Answer = false, nil
	}
}

// InboxPeekType types text into the answer at the cursor.
func (m *OS) InboxPeekType(text string) {
	if p := m.Inbox.Peek; p != nil && p.Composing && text != "" {
		p.Answer.Insert(text, m.ProcessingRemoteKeys)
	}
}

// InboxPeekPaste puts a paste into the answer, on one line.
func (m *OS) InboxPeekPaste(text string) {
	if p := m.Inbox.Peek; p != nil && p.Composing && text != "" {
		p.Answer.Paste(text, m.ProcessingRemoteKeys)
	}
}

// InboxPeekTextKey gives a key to the answer line: enter sends it, esc closes
// it, and every other key edits it.
func (m *OS) InboxPeekTextKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.Inbox.Peek
	if p == nil || !p.Composing {
		return nil
	}
	switch p.Answer.Update(msg, m.ProcessingRemoteKeys) {
	case composer.EventSend:
		return m.InboxPeekSendText()
	case composer.EventClose:
		m.InboxPeekCancelText()
	case composer.EventCopy, composer.EventCut:
		return m.CopyFromEditor(p.Answer.Copied())
	case composer.EventPaste:
		return m.RequestHostPaste()
	}
	return nil
}

// InboxPeekSendText sends the draft as the answer.
func (m *OS) InboxPeekSendText() tea.Cmd {
	p := m.Inbox.Peek
	if p == nil || !p.Composing || p.Answer.Empty() {
		return nil
	}
	text, ok := p.Answer.Submit()
	if !ok {
		return nil
	}
	cmd := m.InboxAnswer(harness.ActionText, text)
	if cmd != nil {
		p.Composing = false
	}
	return cmd
}
