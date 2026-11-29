package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/theme"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/risk"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// Safer approvals in the Inbox: a risky approval that needs a second press to
// allow, a deny that carries a reason, and a plan shown whole with its own
// group and keys. The daemon enforces the second press and the plan digest
// (risk_ack and plan_sha, see session/approval_risk.go); this is the side the
// person sees.
//
//   - A key in the list never answers alone. 1 2 3 and a A r ask first: the
//     card says what will happen, enter does it, and any other key, esc
//     among them, drops it and does nothing else. A sentence typed while the
//     list has the keys, as by a person who thinks a reply box has them,
//     cannot answer an approval however slowly it is typed.
//   - An approval whose command matched a risk rule reads "risky:" on its row
//     and names each rule, and why, in the detail. The peek allows it only
//     on a second press of the same key within inboxRiskPressWindow; any
//     other key resets it.
//   - n on a held approval or plan whose harness takes a reason opens a
//     "Reason:" line; enter denies with what was typed.
//   - A plan is listed under Plans and shown whole in the detail, scrolled
//     with J and K. 1 and 2 approve it only once its last line has been on
//     screen; 3 and n keep it planning.

// inboxRiskPressWindow is how long the first press of an allow on a risky
// item waits for the second.
const inboxRiskPressWindow = 3 * time.Second

// inboxApprovalFetchTimeout bounds the get-approval call.
const inboxApprovalFetchTimeout = 5 * time.Second

// inboxApprovalState is the Inbox's state for the safer approvals.
type inboxApprovalState struct {
	// answer is where an answer stands: armed, asked, asked in the peek, or
	// the reason line open (inbox_answer.go).
	answer inboxAnswer
	// lastKey is the key the Inbox or its peek received last, as the
	// keyboard spells it.
	lastKey string
	// plan is the plan shown in the detail.
	plan inboxPlanView
	// question is the prompt read for a question its pane shows
	// (inbox_question.go).
	question inboxQuestionView
	// refusal is why the last answer key did nothing, for the card of the
	// prompt it was pressed on.
	refusal inboxRefusal
}

// inboxRefusal is why an answer key did not answer the held prompt under
// requestID. The card draws it next to its buttons, where the person looks
// after the key. A toast alone was missed: the card did not change, so the
// key read as lost.
type inboxRefusal struct {
	requestID string
	text      string
}

// refuseAnswer says why an answer key on it did nothing, on its card and as
// a toast.
func (m *OS) refuseAnswer(it session.AttentionItem, text, level string) {
	m.Inbox.approvals.refusal = inboxRefusal{requestID: it.RequestID, text: text}
	// The agents view reuses its last frame until something in it changes.
	m.cockpitTouch()
	m.ShowNotification(text, level, m.Settings.NotificationDuration)
}

// clearAnswerRefusal drops the note of the last refused answer key.
func (m *OS) clearAnswerRefusal() {
	if m.Inbox.approvals.refusal != (inboxRefusal{}) {
		m.Inbox.approvals.refusal = inboxRefusal{}
		m.cockpitTouch()
	}
}

// inboxRefusalLines are the card lines that say why the last answer key on
// it did nothing, if it was the last one refused.
func (m *OS) inboxRefusalLines(it session.AttentionItem, width int) []string {
	r := m.Inbox.approvals.refusal
	if r.text == "" || it.RequestID == "" || r.requestID != it.RequestID {
		return nil
	}
	var lines []string
	for _, l := range wrapPlain(r.text, max(width, 8)) {
		lines = append(lines, "  "+l)
	}
	return lines
}

// answerPressName is the key the person pressed to answer, as the keyboard
// spells it, for "press it again". A key the Inbox did not see falls back to
// the letter of the decision.
func (m *OS) answerPressName(decision string) string {
	if k := m.Inbox.approvals.lastKey; k != "" {
		return k
	}
	return inboxDecisionKey(decision)
}

// inboxPeekAsk is an answer a key in the peek asked for.
type inboxPeekAsk struct {
	action, value string
}

// InboxPeekAsk asks before a key in the peek answers the prompt: the peek
// says what enter does, and any other key drops it. Typed text (t) is a
// whole answer typed on purpose, and is not asked about.
func (m *OS) InboxPeekAsk(action, value string) {
	p := m.Inbox.Peek
	if p == nil {
		return
	}
	m.answerPeekAsk(&inboxPeekAsk{action: action, value: value})
	what := "Answer the prompt"
	switch action {
	case harness.ActionApprove:
		what = "Allow it"
	case harness.ActionApproveAlways:
		what = "Always allow it"
	case harness.ActionDeny:
		what = "Reject it"
	case harness.ActionChoose:
		what = "Choose " + value
	}
	p.Note = what + "? Press enter to do it. Press esc to cancel."
}

// InboxPeekAskOpen reports whether an answer in the peek waits for enter.
func (m *OS) InboxPeekAskOpen() bool {
	return m.Inbox.Peek != nil && m.Inbox.approvals.answer.peekAsk != nil
}

// InboxPeekAskKey takes the key after an answer key in the peek: enter
// sends the answer, any other key drops it and does nothing else.
func (m *OS) InboxPeekAskKey(key string) tea.Cmd {
	a := m.Inbox.approvals.answer.peekAsk
	m.answerEnd(answerPeekAsk, "key after the peek ask")
	if p := m.Inbox.Peek; p != nil {
		p.Note = ""
	}
	if a == nil || key != "enter" {
		return nil
	}
	return m.inboxAnswer(a.action, a.value, true)
}

// inboxConfirm is an answer a list key asked for. It answers the item as it
// was drawn (inboxShownKey) or nothing.
type inboxConfirm struct {
	decision string
	itemID   string
	shown    string
}

// InboxConfirmOpen reports whether an answer waits for enter. It goes when
// its item is no longer under the cursor.
func (m *OS) InboxConfirmOpen() bool {
	c := m.Inbox.approvals.answer.confirm
	if c == nil {
		return false
	}
	if it, ok := m.inboxSelected(); !ok || it.ID != c.itemID {
		m.answerEnd(answerConfirm, "its item left the cursor")
		return false
	}
	return true
}

// InboxConfirmKey takes the key after an answer key: enter sends the
// answer, and any other key drops it and does nothing else.
func (m *OS) InboxConfirmKey(key string) tea.Cmd {
	c := m.Inbox.approvals.answer.confirm
	m.answerEnd(answerConfirm, "key after the ask")
	if c == nil || key != "enter" {
		return nil
	}
	if m.refuseRemoteAnswer("An answer") {
		return nil
	}
	it, ok := m.inboxSelected()
	if !ok || it.ID != c.itemID || inboxShownKey(it) != c.shown {
		if ok {
			m.refuseAnswer(it, "Not answered: this prompt changed after the key. Read it, then answer", "warning")
		} else {
			m.ShowNotification("This prompt just changed. Read it, then answer", "warning", m.Settings.NotificationDuration)
		}
		return nil
	}
	return m.inboxReplyCmd(it, c.decision)
}

// inboxConfirmLine is what the open confirm says on it, if one is open.
func (m *OS) inboxConfirmLine(it session.AttentionItem) (string, bool) {
	c := m.Inbox.approvals.answer.confirm
	if c == nil || c.itemID != it.ID {
		return "", false
	}
	target := printableTitle(inboxRiskTarget(it))
	if r := []rune(target); len(r) > 60 {
		target = string(r[:59]) + "…"
	}
	switch c.decision {
	case session.ApprovalOnce:
		return "Allow " + target + "? Press enter to allow. Press esc to cancel.", true
	case session.ApprovalAlways:
		return "Always allow " + target + "? Press enter to allow it always. Press esc to cancel.", true
	case session.ApprovalAsk:
		return "Hand " + target + " back to the pane? Press enter to do it. Press esc to cancel.", true
	}
	return "Reject " + target + "? Press enter to reject. Press esc to cancel.", true
}

// inboxConfirmHints are the hints while an answer waits for enter.
func inboxConfirmHints(decision string) []overlay.Hint {
	word := "reject"
	switch decision {
	case session.ApprovalOnce, session.ApprovalAlways:
		word = "allow"
	case session.ApprovalAsk:
		word = "hand back"
	}
	return []overlay.Hint{{Key: overlay.EnterKey(), Label: word}, {Key: "esc", Label: "cancel"}}
}

// inboxArmed is one press waiting for its second.
type inboxArmed struct {
	// key names the press: the decision for a list key, or the peek's action
	// and value.
	key string
	// item is the item as it was drawn (inboxShownKey): a second press on an
	// item that changed is a first press again.
	item string
	at   time.Time
	// press is the key that armed it. Any other key resets it.
	press string
}

// inboxReasonLine is the reason typed for a deny.
type inboxReasonLine struct {
	itemID    string
	requestID string
	// ed is the line, a one-line composer. It records a key that did not
	// come from the keyboard, and such a draft is never sent.
	ed *composer.Model
	// wires holds where the line was drawn, for its caret and the mouse.
	wires draftWires
}

// newLineEditor is a one-line composer of at most maxBytes, for an answer
// typed into a prompt: a deny reason, a peek answer, a selector.
func newLineEditor(maxBytes int, placeholder string) *composer.Model {
	return composer.New(composer.Options{SingleLine: true, MaxRows: 3, MaxBytes: maxBytes, Placeholder: placeholder})
}

// inboxPlanView is the plan get-approval served for the selected plan item.
type inboxPlanView struct {
	// requestID and sha name the plan the view holds or is fetching.
	requestID string
	sha       string
	loading   bool
	err       string
	text      string
	// scroll is the first line shown, window how many the card showed
	// last and total how many lines the plan drew, 0 before it was drawn.
	scroll, window, total int
	// body is the plan drawn as Markdown, one styled line each, for the
	// width, theme and look in bodyKey.
	body    []string
	bodyKey inboxPlanBodyKey
	// seenEnd holds the plans, by request id and digest, whose last line has
	// been on screen. 1 and 2 approve only such a plan.
	seenEnd map[string]bool
}

// inboxPlanBodyKey names what a drawn plan body depends on besides its text.
type inboxPlanBodyKey struct {
	width       int
	theme, look uint64
}

// InboxApprovalDetailMsg is a get-approval reply.
type InboxApprovalDetailMsg struct {
	RequestID string
	Detail    *session.ApprovalDetail
	Err       error
}

// inboxEditWords is what this client says on a held edit. It draws no diff,
// so it never allows one: the person reads the edit in the pane.
const inboxEditWords = "Review this edit in the pane. Enter opens the pane."

// inboxIsEdit reports whether an item holds an edit, whose body only a client
// that draws the diff may allow (session.AttentionItem.HeldEdit).
func inboxIsEdit(it session.AttentionItem) bool {
	return it.Kind == session.AttentionApproval && it.HeldEdit
}

// inboxOptions is the answers this client offers on it: the item's options,
// less every allow on an edit. Every key, hint, button and bulk answer reads
// this, not it.Options.
func inboxOptions(it session.AttentionItem) []string {
	if !inboxIsEdit(it) {
		return it.Options
	}
	if slices.Contains(it.Options, session.ApprovalDeny) {
		return []string{session.ApprovalDeny}
	}
	return nil
}

// inboxHeld reports whether an item is an approval or plan the Inbox holds.
func inboxHeld(it session.AttentionItem) bool {
	return (it.Kind == session.AttentionApproval || it.Kind == session.AttentionPlan) && it.RequestID != ""
}

// inboxRisky reports whether an item is an approval a risk rule matched.
func inboxRisky(it session.AttentionItem) bool {
	return len(it.Risk) > 0 && (it.Kind == session.AttentionApproval || it.Kind == session.AttentionPlan)
}

// InboxKeyPressed is told of every key the Inbox or its peek receives, before
// the key acts. A key other than the one that armed a press resets it.
func (m *OS) InboxKeyPressed(key string) {
	st := &m.Inbox.approvals
	st.lastKey = key
	if a := st.answer.armed; st.answer.step == answerArmed && key != a.press {
		m.answerEnd(answerArmed, "another key")
	}
}

// inboxArm records the first press of key on it, or reports the second. It
// returns true when this press is the second one within the window, on the
// same item as it was drawn.
func (m *OS) inboxArm(key string, it session.AttentionItem, now time.Time) bool {
	st := &m.Inbox.approvals
	shown := inboxShownKey(it)
	if a := st.answer.armed; st.answer.step == answerArmed && a.key == key && a.item == shown && now.Sub(a.at) <= inboxRiskPressWindow {
		m.answerEnd(answerArmed, "second press")
		return true
	}
	m.answerArm(inboxArmed{key: key, item: shown, at: now, press: st.lastKey})
	return false
}

// inboxArmedUntil says when the armed press lapses, as a clock time: nothing
// redraws the line when it does, so it names the time rather than implying
// the press is still waiting.
func (m *OS) inboxArmedUntil() string {
	return "by " + m.Inbox.approvals.answer.armed.at.Add(inboxRiskPressWindow).Format("15:04:05")
}

// inboxArmedFor reports whether a press on it is waiting for its second, and
// which key it was.
func (m *OS) inboxArmedFor(it session.AttentionItem, now time.Time) (string, bool) {
	a := m.Inbox.approvals.answer.armed
	if m.Inbox.approvals.answer.step != answerArmed || a.item != inboxShownKey(it) || now.Sub(a.at) > inboxRiskPressWindow {
		return "", false
	}
	return a.key, true
}

// inboxApprovalGate runs the safer-approval checks on an answer from the list
// keys. It returns stop true when the answer must not be asked for now: an
// allow of a plan whose end has not been on screen.
func (m *OS) inboxApprovalGate(it session.AttentionItem, decision string) (stop bool) {
	// A key send-keys typed neither answers nor arms a second press.
	if m.refuseRemoteAnswer("An answer") {
		return true
	}
	if decision == session.ApprovalDeny || decision == session.ApprovalAsk {
		return false
	}
	if it.Kind == session.AttentionPlan && !m.inboxPlanReadToEnd(it) {
		more := m.inboxPlanMoreBelow(it)
		msg := "Not approved. Read the plan to its end first: " + m.inboxKeyOr(config.ActionInboxLast, "G") + " goes to the end"
		if more > 0 {
			msg += ", " + strconv.Itoa(more) + " lines are left to read"
		}
		m.refuseAnswer(it, msg, "info")
		return true
	}
	return false
}

// inboxReplyExtras are what an answer to it carries beyond the decision: the
// rules the person saw for an allow of a risky call, and the digest of the plan
// they read for an allow of a plan.
func inboxReplyExtras(it session.AttentionItem, decision string) map[string]any {
	extra := map[string]any{}
	if decision == session.ApprovalOnce || decision == session.ApprovalAlways {
		if len(it.Risk) > 0 {
			extra["risk_ack"] = slices.Clone(it.Risk)
		}
		if it.Kind == session.AttentionPlan && it.PlanSHA != "" {
			extra["plan_sha"] = it.PlanSHA
		}
	}
	return extra
}

// InboxDenyReason opens the reason line for a deny of the selected approval
// or plan (n).
func (m *OS) InboxDenyReason() (tea.Cmd, bool) {
	it, ok := m.inboxSelected()
	if !ok || !inboxHeld(it) || !slices.Contains(inboxOptions(it), session.ApprovalDeny) {
		return nil, false
	}
	if !it.DenyMessage {
		m.ShowNotification("This agent takes no reason with a reject. 3 rejects it", "warning", m.Settings.NotificationDuration)
		return nil, true
	}
	ed := newLineEditor(inboxReasonMax, "Type the reason, or press enter to reject without one.")
	if m.ProcessingRemoteKeys {
		ed.MarkAutomated()
	}
	m.answerReason(&inboxReasonLine{itemID: it.ID, requestID: it.RequestID, ed: ed})
	return nil, true
}

// InboxReasonOpen reports whether the reason line is open, where every
// printable key is text.
func (m *OS) InboxReasonOpen() bool {
	r := m.Inbox.approvals.answer.reason
	if r == nil {
		return false
	}
	// The line belongs to the item it was opened on. If that item is gone
	// or no longer under the cursor, the line is gone with it.
	it, ok := m.inboxSelected()
	if !ok || it.ID != r.itemID || it.RequestID != r.requestID {
		m.answerEnd(answerReason, "its item left the cursor")
		return false
	}
	return true
}

// InboxReasonPaste puts a paste into the reason, on one line.
func (m *OS) InboxReasonPaste(text string) {
	if r := m.Inbox.approvals.answer.reason; r != nil && text != "" {
		r.ed.Paste(text, m.ProcessingRemoteKeys)
	}
}

// InboxReasonKey gives a key to the reason line: enter denies with it, esc
// closes it, and every other key edits it.
func (m *OS) InboxReasonKey(msg tea.KeyPressMsg) tea.Cmd {
	r := m.Inbox.approvals.answer.reason
	if r == nil {
		return nil
	}
	switch r.ed.Update(msg, m.ProcessingRemoteKeys) {
	case composer.EventSend:
		return m.InboxReasonSend()
	case composer.EventClose:
		m.InboxReasonCancel()
	case composer.EventCopy, composer.EventCut:
		return m.CopyFromEditor(r.ed.Copied())
	case composer.EventPaste:
		return m.RequestHostPaste()
	}
	return nil
}

// inboxReasonMax bounds the reason, the bound the daemon applies too.
const inboxReasonMax = 500

// InboxReasonCancel closes the reason line and drops what was typed.
func (m *OS) InboxReasonCancel() {
	m.answerEnd(answerReason, "esc")
}

// InboxReasonSend denies the item with the reason. An empty reason sends the
// harness's default.
func (m *OS) InboxReasonSend() tea.Cmd {
	r := m.Inbox.approvals.answer.reason
	if r == nil || !m.InboxReasonOpen() {
		return nil
	}
	if r.ed.Automated() || m.ProcessingRemoteKeys {
		m.answerEnd(answerReason, "typed by send-keys")
		m.ShowNotification("A reason that send-keys typed is not sent: only keys from your keyboard answer an approval", "error", m.Settings.NotificationDuration)
		return nil
	}
	it, _ := m.inboxSelected()
	if !inboxShowsWhole(it) || !m.inboxAnswerSettled(it, time.Now()) {
		m.ShowNotification("This prompt just changed. Read it, then answer", "warning", m.Settings.NotificationDuration)
		return nil
	}
	text, ok := r.ed.Submit()
	if !ok {
		// Invisible characters were removed; the line says so.
		return nil
	}
	m.answerEnd(answerReason, "sent")
	return m.inboxReplyCmdWith(it, session.ApprovalDeny, strings.TrimSpace(text))
}

// InboxDetailScroll scrolls the detail under the list, such as a long plan,
// by delta pages: a page is the card's window less one line, so the last
// line of one page is the first of the next.
func (m *OS) InboxDetailScroll(delta int) (tea.Cmd, bool) {
	m.cockpitTouch()
	it, ok := m.inboxSelected()
	if !ok || it.Kind != session.AttentionPlan || it.RequestID == "" {
		return nil, false
	}
	pv := &m.Inbox.approvals.plan
	if pv.requestID != it.RequestID || pv.text == "" {
		return nil, true
	}
	m.inboxPlanScrollTo(pv.scroll + delta*m.inboxPlanPage())
	return nil, true
}

// inboxPlanPage is how far a page key scrolls a plan.
func (m *OS) inboxPlanPage() int {
	return max(m.inboxPlanWindow()-1, 1)
}

// inboxPlanScrollTo puts line at the top of the plan's window, kept in the
// plan, and reports whether the window moved.
func (m *OS) inboxPlanScrollTo(line int) bool {
	pv := &m.Inbox.approvals.plan
	limit := line
	if pv.total > 0 {
		limit = max(pv.total-m.inboxPlanWindow(), 0)
	}
	to := clampInt(line, 0, limit)
	if to == pv.scroll {
		return false
	}
	pv.scroll = to
	m.cockpitTouch()
	return true
}

// inboxPlanMove takes a move key while the selected item is a plan the card
// shows: the page keys scroll it a page, g and G go to its first and last
// lines, and with lines (the keys are in the focus) j and k scroll it a line.
// It reports false when no plan is shown, or the plan is already where the
// key would take it, so the key moves the list or the thread as before.
func (m *OS) inboxPlanMove(action string, lines bool) bool {
	it, ok := m.inboxSelected()
	if !ok || it.Kind != session.AttentionPlan || it.RequestID == "" {
		return false
	}
	pv := &m.Inbox.approvals.plan
	if pv.requestID != it.RequestID || pv.text == "" || pv.total == 0 {
		return false
	}
	to := pv.scroll
	switch action {
	case config.ActionInboxPageDown:
		to += m.inboxPlanPage()
	case config.ActionInboxPageUp:
		to -= m.inboxPlanPage()
	case config.ActionInboxFirst:
		to = 0
	case config.ActionInboxLast:
		to = pv.total
	case config.ActionInboxDown:
		if !lines {
			return false
		}
		to++
	case config.ActionInboxUp:
		if !lines {
			return false
		}
		to--
	default:
		return false
	}
	return m.inboxPlanScrollTo(to)
}

// inboxPlanSelected reports whether the selected item is a held plan.
func (m *OS) inboxPlanSelected() bool {
	it, ok := m.inboxSelected()
	return ok && it.Kind == session.AttentionPlan && inboxHeld(it)
}

// InboxApprovalFetch reads the selected plan's text when the view does not
// hold it yet. It is called after every input and every Inbox delivery while
// the Inbox is up, and costs a comparison when there is nothing to read.
func (m *OS) InboxApprovalFetch() tea.Cmd {
	if !m.ShowInbox || m.Inbox.Peek != nil {
		return nil
	}
	it, ok := m.inboxSelected()
	if !ok || it.Kind != session.AttentionPlan || it.RequestID == "" || it.Host != "" {
		return nil
	}
	pv := &m.Inbox.approvals.plan
	if pv.requestID == it.RequestID && pv.sha == it.PlanSHA && (pv.loading || pv.text != "" || pv.err != "") {
		return nil
	}
	if m.DaemonClient == nil && m.Inbox.call == nil {
		return nil
	}
	seen := pv.seenEnd
	*pv = inboxPlanView{requestID: it.RequestID, sha: it.PlanSHA, loading: true, seenEnd: seen}
	call, id, sessName := m.inboxActCaller(), it.RequestID, it.Session
	return func() tea.Msg {
		raw, err := call("get-approval", map[string]any{"request_id": id, "session": sessName}, inboxApprovalFetchTimeout)
		if err != nil {
			return InboxApprovalDetailMsg{RequestID: id, Err: err}
		}
		var d session.ApprovalDetail
		if err := jsonx.Unmarshal(raw, &d); err != nil {
			return InboxApprovalDetailMsg{RequestID: id, Err: err}
		}
		return InboxApprovalDetailMsg{RequestID: id, Detail: &d}
	}
}

// applyInboxApprovalDetail takes a get-approval reply for the plan view. A
// plan whose digest is not the one on the item is not shown: the item will be
// updated, and read again then.
func (m *OS) applyInboxApprovalDetail(msg InboxApprovalDetailMsg) {
	m.cockpitTouch()
	pv := &m.Inbox.approvals.plan
	if pv.requestID != msg.RequestID {
		return
	}
	pv.loading = false
	switch {
	case msg.Err != nil:
		pv.err = "Could not read the plan: " + msg.Err.Error()
	case msg.Detail.PlanSHA != pv.sha:
		pv.err = "The plan changed while it was read. Move off it and back to read it again"
	default:
		pv.text = msg.Detail.Plan
	}
}

// inboxPlanKey names one plan for seenEnd.
func inboxPlanKey(it session.AttentionItem) string {
	return it.RequestID + "\x00" + it.PlanSHA
}

// inboxPlanReadToEnd reports whether the plan's last line has been on screen.
func (m *OS) inboxPlanReadToEnd(it session.AttentionItem) bool {
	return m.Inbox.approvals.plan.seenEnd[inboxPlanKey(it)]
}

// inboxPlanWindow is how many plan lines the detail shows at once: a third of
// the screen, 8 on a 24 row terminal.
func (m *OS) inboxPlanWindow() int {
	rh := m.GetRenderHeight()
	if rh <= 0 {
		return 8
	}
	n := min(max(rh/3, 3), 16)
	if w := m.Inbox.approvals.plan.window; w > 0 {
		// What the card showed: the scroll keys move by its window.
		n = w
	}
	return n
}

// inboxPlanBody is the plan's text drawn as Markdown at width, the way the
// thread draws an agent's words: headings, lists, code and emphasis styled,
// and the lines of a paragraph the agent broke at its own width joined
// before they are wrapped at this one. Each line is a styled string on the
// card's ground, kept until the text, the width or the look changes.
//
// A line is the plan's bar, which marks it as the agent's text, then the
// Markdown, width cells in all.
func (m *OS) inboxPlanBody(width int) []string {
	pv := &m.Inbox.approvals.plan
	l := m.cockpitLook()
	key := inboxPlanBodyKey{width: width, theme: theme.Generation(), look: m.Inbox.ck.lookGen}
	if pv.body != nil && pv.bodyKey == key {
		return pv.body
	}
	bar := "│ "
	if overlay.UseASCII() {
		bar = "| "
	}
	inner := max(width-4, 8)
	// Each line loses what the terminal would read as a control, as the
	// plain lines did, before the Markdown is read.
	src := strings.Split(strings.ReplaceAll(pv.text, "\t", "    "), "\n")
	for i, s := range src {
		src[i] = printableRunes(s)
	}
	md := m.ckMarkdown(l, strings.Join(src, "\n"), inner)
	var c, row *ckCanvas
	out := make([]string, len(md))
	for i, ln := range md {
		c = c.reset(inner, 1, l.panel)
		row = row.reset(inner+4, 1, l.panel)
		row.text(2, 0, 0, ckSeg{t: bar, fg: l.pal.FgMute})
		row.draw(4, 0, inner, ckRender(c, inner, ln))
		out[i] = row.render()
	}
	pv.body, pv.bodyKey = out, key
	return out
}

// inboxPlanMoreBelow is how many plan lines are below the window.
func (m *OS) inboxPlanMoreBelow(it session.AttentionItem) int {
	pv := &m.Inbox.approvals.plan
	if pv.requestID != it.RequestID || pv.text == "" {
		return 0
	}
	return max(pv.total-(pv.scroll+m.inboxPlanWindow()), 0)
}

// inboxPlanDetail is the plan under the cursor: who asks, the plan's lines
// behind a bar that marks them as the agent's text, what 2 also sets, and how
// much is left to read. Drawing the window that holds the last line records
// the plan as read to its end, when the panel fits the screen whole.
func (m *OS) inboxPlanDetail(it session.AttentionItem, width int) []string {
	width = max(width-2, 8)
	pv := &m.Inbox.approvals.plan
	head := "Plan from " + inboxWho(it)
	if it.Harness != "" {
		head += " (" + it.Harness + ")"
	}
	var lines []string
	add := func(indent, s string) {
		for _, l := range wrapPlain(s, width-len(indent)) {
			lines = append(lines, indent+l)
		}
	}
	// Until the plan is read, its title stands for it: the card's title
	// only asks. Once read, the plan's own heading is its first line.
	switch {
	case pv.requestID != it.RequestID || pv.loading:
		add("  ", inboxPlanTitle(it))
		add("  ", head+", "+strconv.Itoa(it.PlanLines)+" lines. Reading the plan...")
		return lines
	case pv.err != "":
		add("  ", inboxPlanTitle(it))
		add("  ", head+". "+pv.err+". Enter answers it in the pane.")
		return lines
	}
	body := m.inboxPlanBody(width)
	window := min(max(m.GetRenderHeight()/3, 3), 16)
	if m.Inbox.ck.zoom {
		// Zoomed, the card has the whole focus.
		window = len(body)
	}
	if room := m.Inbox.ck.cardRoom; room > 0 {
		// The card holds the title, the head, the window, what always
		// sets and the line under it, which can wrap once.
		fixed := len(lines) + 1 + 2
		if slices.Contains(it.Options, session.ApprovalAlways) {
			fixed += len(it.AlwaysScope)
		}
		window = max(min(window, room-fixed), 1)
	}
	pv.window, pv.total = window, len(body)
	pv.scroll = clampInt(pv.scroll, 0, max(len(body)-window, 0))
	end := min(pv.scroll+window, len(body))
	// Where the window is, in lines as the card draws them. The card's
	// title names who asks.
	if len(body) <= window {
		head = plural.Count(len(body), "line") + ", all shown"
	} else {
		head = "Lines " + strconv.Itoa(pv.scroll+1) + "-" + strconv.Itoa(end) + " of " + strconv.Itoa(len(body))
	}
	add("  ", head)
	lines = append(lines, body[pv.scroll:end]...)
	if slices.Contains(it.Options, session.ApprovalAlways) {
		for _, rule := range it.AlwaysScope {
			add("  ", m.inboxKeyOr(config.ActionInboxAllowAlways, "A")+" also sets: "+printableTitle(rule))
		}
	}
	if more := len(body) - end; more > 0 {
		add("  ", plural.Count(more, "more line")+". Read to the end to approve: "+m.inboxKeyOr(config.ActionInboxDetailDown, "J")+" "+m.inboxKeyOr(config.ActionInboxDetailUp, "K")+" page, "+m.inboxKeyOr(config.ActionInboxLast, "G")+" end, "+m.inboxKeyOr(config.ActionInboxZoom, "Z")+" zoom.")
		return append(lines, m.inboxRefusalLines(it, width-2)...)
	}
	// The window holds the last line. It has been read only if the panel
	// fits the screen: on one too short, the panel is squeezed past its
	// minimum and the bottom of the detail is cut off.
	if !m.inboxDetailFits(len(lines)) {
		add("  ", "The screen is too short to show the whole plan. Enter answers it in the pane.")
		return lines
	}
	if pv.seenEnd == nil {
		pv.seenEnd = make(map[string]bool)
	}
	pv.seenEnd[inboxPlanKey(it)] = true
	return append(lines, m.inboxRefusalLines(it, width-2)...)
}

// inboxDetailFits reports whether the Inbox panel, with n detail lines under
// the list, fits the screen whole: the panel's chrome, the scroll line, the
// rule and lines of the detail, and the fewest rows the list is squeezed to.
// The key hints are not counted, since the panel drops them before anything
// else. An unknown screen size is read as not fitting.
func (m *OS) inboxDetailFits(n int) bool {
	if m.ShowInbox {
		// The cockpit's card says how many detail lines it shows whole.
		return n <= m.Inbox.ck.cardRoom
	}
	rh := m.GetRenderHeight()
	return rh > 0 && panelChromeRows+1+n+1+minPanelRows <= rh
}

// inboxRiskLines names each rule a risky item matched and why.
func inboxRiskLines(it session.AttentionItem, width int) []string {
	var lines []string
	for _, name := range it.Risk {
		for _, l := range wrapPlain("Risky: "+printableTitle(name)+", "+inboxRiskWhy(name), width) {
			lines = append(lines, "  "+l)
		}
	}
	return lines
}

// inboxRiskWhy is what a rule guards against, for a shipped rule, and where
// it came from for one of the person's.
func inboxRiskWhy(name string) string {
	if why, ok := risk.Why(name); ok {
		return why
	}
	return "a rule in your config"
}

// inboxDecisionKey is the list key that sends decision.
func inboxDecisionKey(decision string) string {
	for _, a := range inboxAnswerOrder {
		if a.decision == decision {
			return a.key
		}
	}
	return decision
}

// inboxPlanTitle is a plan's title, without the Markdown of a heading.
func inboxPlanTitle(it session.AttentionItem) string {
	title := strings.TrimPrefix(printableTitle(it.Summary), "plan: ")
	title = strings.TrimSpace(strings.TrimLeft(title, "#"))
	if title == "" {
		title = "a plan"
	}
	return title
}

// inboxPlanRowText is a plan's row: its title and how long it is.
func inboxPlanRowText(it session.AttentionItem) string {
	title := inboxPlanTitle(it)
	if it.PlanLines > 0 {
		title += " (" + strconv.Itoa(it.PlanLines) + " lines)"
	}
	return title
}

// inboxDetailExtra is the card's detail for an item the safer approvals
// draw: a plan, a risky approval, an approval that takes a reason, and the
// reason line itself. ok is false for every other item.
func (m *OS) inboxDetailExtra(it session.AttentionItem) (detail func(width int) []string, ok bool) {
	if m.InboxReasonOpen() {
		r := m.Inbox.approvals.answer.reason
		return func(width int) []string {
			pal := m.cockpitPalette()
			bg := pal.Surface
			st := overlay.Style(bg)
			var lines []string
			for _, l := range wrapPlain(printableTitle(it.Summary), max(width-4, 8)) {
				lines = append(lines, overlay.Fill(st.Foreground(pal.Fg).Render("  "+l), width, bg))
			}
			lines = append(lines, overlay.Fill(st.Foreground(overlay.Readable(pal.FgDim, bg)).Render("  Reason:"), width, bg))
			for _, l := range r.ed.Render(max(width-2, 8), composerStyles(pal), bg) {
				lines = append(lines, st.Render("  ")+l)
			}
			return lines
		}, true
	}
	held := inboxHeld(it)
	switch {
	case it.Kind == session.AttentionPlan && held:
		return func(width int) []string { return m.inboxPlanDetail(it, width) }, true
	case it.Kind == session.AttentionApproval && held && (inboxRisky(it) || it.DenyMessage):
		now := time.Now()
		return func(width int) []string {
			lines := inboxApprovalDetail(it, width)
			if !inboxShowsWhole(it) {
				return lines
			}
			lines = append(lines, inboxRiskLines(it, max(width-2, 8))...)
			lines = append(lines, m.inboxRefusalLines(it, max(width-2, 8))...)
			if line, ok := m.inboxConfirmLine(it); ok {
				for _, l := range wrapPlain(line, max(width-2, 8)) {
					lines = append(lines, "  "+l)
				}
			}
			if key, armed := m.inboxArmedFor(it, now); armed {
				press := m.Inbox.approvals.answer.armed.press
				if press == "" {
					press = inboxDecisionKey(key)
				}
				for _, l := range wrapPlain("Press "+press+" again "+m.inboxArmedUntil()+" to allow "+printableTitle(inboxRiskTarget(it)), max(width-2, 8)) {
					lines = append(lines, "  "+l)
				}
			}
			return lines
		}, true
	case it.Kind == session.AttentionApproval && inboxRisky(it):
		// An approval nobody holds: the rules say what the peek's second
		// press is about.
		return func(width int) []string {
			lines := wrapPlain("  "+printableTitle(it.Summary), max(width-2, 8))
			return append(lines, inboxRiskLines(it, max(width-2, 8))...)
		}, true
	}
	return nil, false
}

// inboxRiskTarget is what an allow of a risky item allows, as its line says
// it: the command after "approve Tool: ".
func inboxRiskTarget(it session.AttentionItem) string {
	if _, text := risk.ParseSummary(it.Summary); text != "" {
		return text
	}
	return it.Summary
}

// inboxPeekApproves reports whether a peek answer allows the call: approve,
// always, and a digit, which the peek cannot tell from an allow. d denies,
// and typed text is a whole answer typed on purpose.
func inboxPeekApproves(action string) bool {
	switch action {
	case harness.ActionApprove, harness.ActionApproveAlways, harness.ActionChoose:
		return true
	}
	return false
}

// inboxPeekRiskGate is the peek's second press on a risky prompt. It returns
// the rules to acknowledge and whether the answer may be sent now.
func (m *OS) inboxPeekRiskGate(p *inboxPeek, action, value string, confirmed bool) ([]string, bool) {
	cur, ok := m.inboxItem(p.Item.ID)
	if !ok {
		cur = p.Item
	}
	if !inboxRisky(cur) || action == harness.ActionDeny {
		return nil, true
	}
	if action == harness.ActionText {
		return slices.Clone(cur.Risk), true
	}
	if !inboxPeekApproves(action) {
		return nil, true
	}
	if confirmed {
		// Enter after the peek asked is the second step.
		return slices.Clone(cur.Risk), true
	}
	key := "peek:" + action
	if action == harness.ActionChoose {
		key += ":" + value
	}
	if !m.inboxArm(key, cur, time.Now()) {
		press := m.Inbox.approvals.answer.armed.press
		if press == "" {
			press = "it"
		}
		p.Note = "Risky: " + strings.Join(cur.Risk, ", ") + ". Press " + press + " again " + m.inboxArmedUntil() + " to allow " + printableTitle(inboxRiskTarget(cur)) + "."
		return nil, false
	}
	return slices.Clone(cur.Risk), true
}

// paneApprovalWord is the need word for a pane blocked on an approval the
// Inbox marked: plan for a plan, risky for a call a risk rule matched, and
// kind otherwise.
func (m *OS) paneApprovalWord(windowID, kind string) string {
	if len(m.Inbox.Items) == 0 || windowID == "" {
		return kind
	}
	for _, it := range m.Inbox.Items {
		if it.Window != windowID || it.Host != "" {
			continue
		}
		switch {
		case it.Kind == session.AttentionPlan:
			return inboxWordPlan
		case it.Kind == session.AttentionApproval && len(it.Risk) > 0:
			return inboxWordRisky
		}
	}
	return kind
}

// The need words the safer approvals add to approval and question.
const (
	inboxWordPlan  = "plan"
	inboxWordRisky = "risky"
)
