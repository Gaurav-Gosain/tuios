package app

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
)

type machineRight struct {
	known, respond bool
	fetched, busy  bool
	stale          uint64
	name           string
	asked          string
}

// InboxRightsMsg is what another machine lets this one do.
type InboxRightsMsg struct {
	Machine string
	// Name is the name that the machine knows this one by.
	Name string
	// Known is false when the machine did not say.
	Known   bool
	Respond bool
	gen     uint64
}

// InboxAccessAskedMsg is the answer to a request to answer agents on another
// machine.
type InboxAccessAskedMsg struct {
	Machine string
	Status  string
	Err     error
	id      string
	item    session.AttentionItem
	after   bool
}

func (m *OS) inboxFar(it session.AttentionItem) bool { return it.Host != "" || m.AttachedHost != "" }

func (m *OS) machineRightOf(it session.AttentionItem) machineRight {
	if r := m.Inbox.rights[m.itemMachine(it.Host)]; r != nil {
		return *r
	}
	return machineRight{}
}

func (m *OS) rightFor(machine string) *machineRight {
	r := m.Inbox.rights[machine]
	if r == nil {
		if m.Inbox.rights == nil {
			m.Inbox.rights = map[string]*machineRight{}
		}
		r = &machineRight{}
		m.Inbox.rights[machine] = r
	}
	return r
}

func (m *OS) staleRights() {
	for _, r := range m.Inbox.rights {
		r.fetched = false
		r.stale++
	}
}

// InboxRightsFetch asks each far machine that has a question in the Inbox
// what this machine may do there. It does nothing when the answers are fresh.
func (m *OS) InboxRightsFetch() tea.Cmd {
	if m.DaemonClient == nil && m.Inbox.call == nil {
		return nil
	}
	var cmds []tea.Cmd
	for _, it := range m.Inbox.Items {
		if it.RequestID == "" || !m.inboxFar(it) {
			continue
		}
		machine := m.itemMachine(it.Host)
		r := m.rightFor(machine)
		if r.fetched || r.busy {
			continue
		}
		r.busy = true
		cmds = append(cmds, rightsCmd(m.farCaller(it.Host), machine, r.stale))
	}
	return batchCmds(cmds...)
}

func (m *OS) farCaller(host string) inboxVerbCall {
	if host == "" || m.Inbox.call != nil {
		return m.machineCaller(m.itemMachine(host))
	}
	return m.personLinkTo(host).call
}

func rightsCmd(call inboxVerbCall, machine string, gen uint64) tea.Cmd {
	return func() tea.Msg {
		msg := InboxRightsMsg{Machine: machine, gen: gen}
		raw, err := call("hello", map[string]any{"client": "tuios"}, accessAskTimeout)
		var res struct {
			Allow []string `json:"link_allow"`
			Table string   `json:"link_table"`
			Name  string   `json:"link_name"`
		}
		if err == nil && jsonx.Unmarshal(raw, &res) == nil {
			msg.Known, msg.Name = res.Table != "", res.Name
			msg.Respond = slices.Contains(res.Allow, config.LinkAllowRespond)
		}
		return msg
	}
}

func onlyThere(it session.AttentionItem) bool {
	return it.Access != nil || it.Upgrade != nil || it.Plugin != nil || it.Secret != nil
}

func (m *OS) refuseThere(it session.AttentionItem) bool {
	if !m.inboxThere(it) {
		return false
	}
	m.ShowNotification("Answer this on "+printableTitle(m.itemMachine(it.Host))+". The card says how.", "info", m.Settings.NotificationDuration)
	return true
}

func (m *OS) noteAccessRefused(host string, err error) {
	if session.VerbErrCode(err) != session.ErrVerbForbidden || host == "" {
		return
	}
	if e, ok := err.(*machineAccessErr); ok { //nolint:errorlint // asksForAccess returns it bare
		m.rightFor(host).asked = session.AccessOpen
		if e.refused {
			m.rightFor(host).asked = session.AccessRefused
		}
	}
	m.staleRights()
}

func (m *OS) thereTitle(rows []ckRow) string {
	machine := ""
	for _, r := range rows {
		if !r.hasItem {
			continue
		}
		at := m.itemMachine(r.item.Host)
		if machine != "" && machine != at {
			return "other machines"
		}
		machine = at
	}
	return ckHostLabel(machine)
}

func (m *OS) agentsHere(agents []sidebarAgentEntry) []sidebarAgentEntry {
	if n, _ := m.thereItems(); n == 0 {
		return agents
	}
	return slices.DeleteFunc(slices.Clone(agents), func(e sidebarAgentEntry) bool {
		return slices.ContainsFunc(m.Inbox.Items, func(it session.AttentionItem) bool {
			return it.Window != "" && it.Host == e.Host && it.Session == e.SessionID && it.Window == e.WindowID && m.inboxThere(it)
		})
	})
}

func (m *OS) applyInboxRights(msg InboxRightsMsg) tea.Cmd {
	r := m.rightFor(msg.Machine)
	r.busy, r.fetched = false, r.stale == msg.gen
	r.known, r.respond, r.name = msg.Known, msg.Respond, msg.Name
	if r.respond {
		r.asked = ""
	}
	if r.known && !r.respond {
		m.clearAnswerRefusal()
	}
	m.inboxChanged()
	m.cockpitTouch()
	return batchCmds(m.sendKept(msg.Machine), m.InboxRightsFetch())
}

func (m *OS) inboxLacksRight(it session.AttentionItem) bool {
	if !m.inboxFar(it) || it.RequestID == "" || onlyThere(it) {
		return false
	}
	r := m.machineRightOf(it)
	return r.known && !r.respond
}

func (m *OS) inboxNeedsYes(it session.AttentionItem) bool {
	return m.inboxLacksRight(it) && m.machineRightOf(it).asked != session.AccessRefused
}

func (m *OS) inboxThere(it session.AttentionItem) bool {
	if !m.inboxFar(it) || (it.Kind != session.AttentionAsk && !inboxHeld(it)) {
		return false
	}
	return onlyThere(it) || m.inboxLacksRight(it) && !m.inboxNeedsYes(it)
}

func (m *OS) inboxMayDismiss(it session.AttentionItem) bool {
	return !m.inboxLacksRight(it) || m.inboxNeedsYes(it)
}

const inboxKeepFor = 10 * time.Minute

type inboxKept struct {
	itemID, machine string
	shown, what     string
	request         string
	at              time.Time
	send            func() tea.Cmd
}

func (m *OS) keepAnswer(it session.AttentionItem, what string, send func() tea.Cmd) bool {
	if !m.inboxNeedsYes(it) || m.notThePersonsKey() {
		return false
	}
	shown := inboxShownKey(it)
	m.Inbox.approvals.kept = &inboxKept{itemID: it.ID, machine: m.itemMachine(it.Host), shown: shown, what: what, request: it.RequestID, at: time.Now(), send: send}
	m.answerAsk(&inboxConfirm{decision: inboxAskYes, itemID: it.ID, shown: m.Inbox.shown.since})
	m.cockpitTouch()
	return true
}

const inboxAskYes = "ask-yes"

func (m *OS) inboxKeptFor(it session.AttentionItem) *inboxKept {
	k := m.Inbox.approvals.kept
	if k == nil || k.itemID != it.ID || k.shown != inboxShownKey(it) || time.Since(k.at) > inboxKeepFor {
		return nil
	}
	return k
}

func (m *OS) inboxAsksYes(it session.AttentionItem) bool {
	c := m.Inbox.approvals.answer.confirm
	return c != nil && c.decision == inboxAskYes && c.itemID == it.ID
}

func (m *OS) inboxYesWords(it session.AttentionItem) []string {
	where := printableTitle(m.itemMachine(it.Host))
	k := m.inboxKeptFor(it)
	switch {
	case m.inboxAsksYes(it) && k != nil && m.opensThere(it):
		return []string{"Your answer: " + k.what, "First, " + where + " asks you one time if this machine may answer."}
	case m.inboxAsksYes(it) && k != nil:
		return []string{"Your answer: " + k.what, "First, " + where + " asks you one time if this machine may answer. Press enter, then say Yes in tuios on " + where + "."}
	case k != nil:
		return []string{"Your answer waits: " + k.what + ". It goes when you say Yes on " + where + "."}
	}
	return []string{"The first time, " + where + " asks you if this machine may answer."}
}

type inboxThereDoneMsg struct {
	item session.AttentionItem
	err  error
}

func (m *OS) applyInboxThereDone(msg inboxThereDoneMsg) tea.Cmd {
	if msg.err != nil {
		where := printableTitle(m.itemMachine(msg.item.Host))
		m.refuseAnswer(msg.item, "The question did not open on "+where+". Open tuios on "+where+" and say Yes there", "error")
	}
	m.staleRights()
	if m.inboxNeedsYes(msg.item) {
		return m.requestYes(msg.item, true)
	}
	return m.InboxRightsFetch()
}

func (m *OS) inboxThereDetail(it session.AttentionItem, width int) []string {
	words := []string{m.inboxThereWords(it)}
	if m.inboxNeedsYes(it) {
		words = m.inboxYesWords(it)
	} else if refusal := m.inboxRefusalText(it); refusal != "" {
		words = append(words, refusal)
	}
	var lines []string
	for _, w := range words {
		if w == "" {
			lines = append(lines, "")
			continue
		}
		for _, l := range wrapPlain(w, max(width-2, 8)) {
			lines = append(lines, "  "+l)
		}
	}
	return lines
}

func (m *OS) farDetail(it session.AttentionItem, there bool, inner int) []string {
	words := printableTitle(it.Summary)
	if s, ok := strings.CutSuffix(words, " here?"); ok && it.Access != nil {
		words = s + " on " + printableTitle(m.itemMachine(it.Host)) + "?"
	}
	lines := wrapPlain(words, inner)
	if !there && len(lines) > 2 {
		lines = append(lines[:1], chromekit.Ellipsis())
	}
	if there && it.Access == nil && it.Kind == session.AttentionAsk && len(it.Options) > 0 {
		lines = append(lines, wrapPlain("Answers: "+printableTitle(strings.Join(it.Options, ", ")), inner)...)
	}
	for i := range lines {
		lines[i] = "  " + lines[i]
	}
	return append(append(lines, ""), m.inboxThereDetail(it, inner+2)...)
}

func (m *OS) inboxIsOwnAsk(it session.AttentionItem) bool {
	name := m.machineRightOf(it).name
	return name != "" && it.Access != nil && it.Access.Kind == session.AccessMachine && strings.EqualFold(it.Access.Machine, name)
}

func (m *OS) windowThere(w *terminal.Window) bool {
	return m.AttachedHost != "" && slices.ContainsFunc(m.Inbox.Items, func(it session.AttentionItem) bool {
		return it.Host == "" && it.Window == w.ID && m.inboxThere(it)
	})
}

func (m *OS) inboxHidden(it session.AttentionItem) bool {
	if !m.inboxFar(it) {
		return false
	}
	return it.Given != nil || it.Access != nil && it.Access.Access == config.LinkAllowRespond && m.inboxIsOwnAsk(it)
}

func (m *OS) thereItems() (n int, where string) {
	var rows []ckRow
	for _, it := range m.Inbox.Items {
		if m.inboxThere(it) && !m.inboxHidden(it) {
			rows = append(rows, ckRow{item: it, hasItem: true})
		}
	}
	return len(rows), m.thereTitle(rows)
}

func (m *OS) inboxThereWords(it session.AttentionItem) string {
	where := printableTitle(m.itemMachine(it.Host))
	switch {
	case it.Access != nil:
		return "Only a tuios on " + where + " can answer this. Open tuios on " + where + ". A message there names the key that opens the request."
	case onlyThere(it):
		return "Only a tuios on " + where + " can answer this. Open tuios on " + where + "."
	}
	return "You said No on " + where + ", so this machine may not answer. To change it, open tuios on " + where + " and go to Settings, Daemon, Access."
}

func (m *OS) sendKept(machine string) tea.Cmd {
	k := m.Inbox.approvals.kept
	if k == nil || k.machine != machine || !m.rightFor(machine).respond {
		return nil
	}
	m.Inbox.approvals.kept = nil
	it, ok := m.inboxItem(k.itemID)
	if !ok {
		return nil
	}
	if k.shown != inboxShownKey(it) || time.Since(k.at) > inboxKeepFor {
		m.refuseAnswer(it, "Not answered: this question changed or waited too long. Read it, then answer", "warning")
		return nil
	}
	m.Inbox.approvals.sent = k
	return k.send()
}

func (m *OS) keptArrived(request string) bool {
	k := m.Inbox.approvals.sent
	if k == nil || request == "" || k.request != request {
		return false
	}
	m.Inbox.approvals.sent = nil
	m.ShowNotification(printableTitle(k.machine)+" got your answer: "+printableTitle(k.what), "success", m.Settings.NotificationDuration)
	return true
}

func clientInPane() bool {
	return os.Getenv(envvars.PaneID) != "" || os.Getenv(envvars.WindowID) != ""
}

func (m *OS) thereHost(it session.AttentionItem) (federation.Host, bool) {
	if m.UserConfig == nil || m.DaemonClient == nil || m.DaemonClient.Served || clientInPane() {
		return federation.Host{}, false
	}
	machine := m.itemMachine(it.Host)
	for _, h := range session.HostsFromConfig(m.UserConfig) {
		if h.Name == machine {
			return h, h.Addr != "" && h.Transport != "trp"
		}
	}
	return federation.Host{}, false
}

func (m *OS) opensThere(it session.AttentionItem) bool {
	_, ok := m.thereHost(it)
	return ok
}

func (m *OS) openYes(it session.AttentionItem, id string) tea.Cmd {
	h, ok := m.thereHost(it)
	if !ok || id == "" {
		return nil
	}
	args, err := h.OpenArgs("access", "answer", id, "--here", h.Name)
	if err != nil {
		return nil
	}
	c := m.editorCommand(exec.Command(federation.SSHBinary(), args...)) //nolint:gosec // the argv is the person's own [hosts] table
	return tea.Sequence(m.releaseHostPixelMouse(), m.execProcess(c, func(err error) tea.Msg { return inboxThereDoneMsg{item: it, err: err} }))
}

func (m *OS) requestYes(it session.AttentionItem, after bool) tea.Cmd {
	if m.refuseRemoteAnswer("An answer") || !m.inboxCanAct("Answering") {
		return nil
	}
	nonce := m.inboxNonce()
	if nonce == "" {
		m.ShowNotification(m.noNonceText(), "error", m.Settings.NotificationDuration*2)
		return nil
	}
	call, machine := m.farCaller(it.Host), m.itemMachine(it.Host)
	return func() tea.Msg {
		status, id, err := requestAccess(call, config.LinkAllowRespond, nonce)
		return InboxAccessAskedMsg{Machine: machine, Status: status, Err: err, id: id, item: it, after: after}
	}
}

func (m *OS) applyInboxAccessAsked(msg InboxAccessAskedMsg) tea.Cmd {
	if msg.Err != nil {
		m.refuseAnswer(msg.item, "The question did not reach "+printableTitle(msg.Machine)+": "+inboxActErr(msg.Err, msg.Machine), "error")
		return nil
	}
	m.rightFor(msg.Machine).asked = msg.Status
	if msg.Status == session.AccessRefused {
		m.Inbox.approvals.kept = nil
	}
	m.staleRights()
	m.inboxChanged()
	m.cockpitTouch()
	if msg.Status == session.AccessOpen && !msg.after {
		if cmd := m.openYes(msg.item, msg.id); cmd != nil {
			return cmd
		}
	}
	return m.InboxRightsFetch()
}

// InboxUndoneMsg says whether an access that the person gave was taken back.
type InboxUndoneMsg struct {
	Machine string
	Err     error
}

func (m *OS) inboxUndoGiven(it session.AttentionItem) tea.Cmd {
	if m.refuseRemoteAnswer("Undo") || !m.inboxCanAct("Undo") {
		return nil
	}
	nonce, ok := m.signedNonce()
	if !ok {
		return nil
	}
	call, given := m.inboxCaller(), *it.Given
	return func() tea.Msg {
		_, err := call("remove-access", map[string]any{"id": given.ID, "human_nonce": nonce}, accessAskTimeout)
		return InboxUndoneMsg{Machine: given.Machine, Err: err}
	}
}

func (m *OS) applyInboxUndone(msg InboxUndoneMsg) {
	if msg.Err != nil {
		m.ShowNotification("The access was not removed. "+verbErrorSentence(msg.Err), "error", m.Settings.NotificationErrorDuration)
		return
	}
	m.ShowNotification(printableTitle(msg.Machine)+" may not answer agents here now", "success", m.Settings.NotificationDuration)
}

func requestAccess(call inboxVerbCall, access, nonce string) (status, id string, err error) {
	params := map[string]any{"access": access, "human_nonce": nonce}
	here := localDaemonInstance()
	if here != "" {
		params["instance"] = here
	}
	raw, err := call("request-access", params, accessAskTimeout)
	if here != "" && session.VerbErrCode(err) == session.ErrVerbInvalidParams {
		delete(params, "instance")
		raw, err = call("request-access", params, accessAskTimeout)
	}
	if err != nil {
		return "", "", err
	}
	var res struct {
		Status string `json:"status"`
		ID     string `json:"question_id"`
	}
	err = jsonx.Unmarshal(raw, &res)
	return res.Status, res.ID, err
}
