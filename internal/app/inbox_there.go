package app

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type inboxThereMsg func(m *OS) tea.Cmd

type machineRight struct {
	machine, name  string
	known, respond bool
	fetched, busy  bool
	asked          string
}

type itemRight int

const (
	rightHeld itemRight = iota
	rightAsks
	rightRefused
	rightOnlyThere
)

func (m *OS) inboxFar(it *session.AttentionItem) bool { return it.Host != "" || m.AttachedHost != "" }

func (m *OS) rightFor(machine string) *machineRight {
	rights := m.Inbox.rights
	for i := range rights {
		if rights[i].machine == machine {
			return &rights[i]
		}
	}
	m.Inbox.rights = append(rights, machineRight{machine: machine})
	return &m.Inbox.rights[len(rights)]
}

func (m *OS) staleRights() {
	m.Inbox.rightsGen++
	for i := range m.Inbox.rights {
		m.Inbox.rights[i].fetched = false
	}
}

func (m *OS) inboxRight(it *session.AttentionItem) itemRight {
	if !m.inboxFar(it) || it.RequestID == "" {
		return rightHeld
	}
	if it.Access != nil || it.Upgrade != nil || it.Plugin != nil || it.Secret != nil {
		return rightOnlyThere
	}
	r := m.rightFor(m.itemMachine(it.Host))
	switch {
	case !r.known || r.respond:
		return rightHeld
	case r.asked == session.AccessRefused:
		return rightRefused
	}
	return rightAsks
}

func (m *OS) inboxMay(it *session.AttentionItem) bool {
	r := m.inboxRight(it)
	return r == rightHeld || r == rightOnlyThere
}

func (m *OS) inboxThere(it *session.AttentionItem) bool {
	return m.inboxRight(it) >= rightRefused && (it.Kind == session.AttentionAsk || inboxHeld(*it))
}

// InboxRightsFetch asks each far machine that has a question in the Inbox
// what this machine may do there. It does nothing when the answers are fresh.
func (m *OS) InboxRightsFetch() tea.Cmd {
	if m.DaemonClient == nil && m.Inbox.call == nil {
		return nil
	}
	var cmd tea.Cmd
	for i := range m.Inbox.Items {
		it := &m.Inbox.Items[i]
		if it.RequestID == "" || !m.inboxFar(it) {
			continue
		}
		r := m.rightFor(m.itemMachine(it.Host))
		if !r.fetched && !r.busy {
			r.busy = true
			cmd = batchCmds(cmd, rightsCmd(m.farCaller(it.Host), r.machine, m.Inbox.rightsGen))
		}
	}
	return cmd
}

func (m *OS) farCaller(host string) inboxVerbCall {
	if host == "" || m.Inbox.call != nil {
		return m.machineCaller(m.itemMachine(host))
	}
	return m.personLinkTo(host).call
}

func rightsCmd(call inboxVerbCall, machine string, gen uint64) tea.Cmd {
	return func() tea.Msg {
		raw, err := call("hello", map[string]any{"client": "tuios"}, accessAskTimeout)
		var res struct {
			Allow []string `json:"link_allow"`
			Table string   `json:"link_table"`
			Name  string   `json:"link_name"`
		}
		if err == nil {
			_ = jsonx.Unmarshal(raw, &res)
		}
		return inboxThereMsg(func(m *OS) tea.Cmd {
			r := m.rightFor(machine)
			r.busy, r.fetched = false, m.Inbox.rightsGen == gen
			r.known, r.respond, r.name = res.Table != "", slices.Contains(res.Allow, config.LinkAllowRespond), res.Name
			if r.respond {
				r.asked = ""
			} else if r.known {
				m.clearAnswerRefusal()
			}
			m.inboxChanged()
			m.cockpitTouch()
			return batchCmds(m.sendKept(r), m.InboxRightsFetch())
		})
	}
}

func (m *OS) whereOf(it *session.AttentionItem) string { return printableTitle(m.itemMachine(it.Host)) }

func (m *OS) refuseThere(it *session.AttentionItem) bool {
	if !m.inboxThere(it) {
		return false
	}
	m.ShowNotification("Answer this on "+m.whereOf(it)+". The card says how.", "info", m.Settings.NotificationDuration)
	return true
}

func (m *OS) noteAccessRefused(host string, err error) {
	if session.VerbErrCode(err) != session.ErrVerbForbidden || host == "" {
		return
	}
	if e, ok := err.(*machineAccessErr); ok { //nolint:errorlint // asksForAccess returns it bare
		asked := session.AccessOpen
		if e.refused {
			asked = session.AccessRefused
		}
		m.rightFor(host).asked = asked
	}
	m.staleRights()
}

func (m *OS) windowThere(host, window string) bool {
	for i := range m.Inbox.Items {
		if it := &m.Inbox.Items[i]; it.Window == window && window != "" && it.Host == host && m.inboxThere(it) {
			return true
		}
	}
	return false
}

func (m *OS) thereItems() (n int, where string) {
	for i := range m.Inbox.Items {
		it := &m.Inbox.Items[i]
		if !m.inboxThere(it) || m.inboxHidden(it) {
			continue
		}
		at := ckHostLabel(m.itemMachine(it.Host))
		if n++; n > 1 && at != where {
			at = "other machines"
		}
		where = at
	}
	return n, where
}

const inboxKeepFor = 10 * time.Minute

type inboxKept struct {
	itemID, shown, what string
	machine, request    string
	at                  time.Time
	decision, message   string
	extra               map[string]any
}

const (
	inboxAskYes      = "ask-yes"
	inboxKeptDismiss = "dismiss"
)

func (m *OS) keepAnswer(it *session.AttentionItem, what, decision, message string, extra map[string]any) bool {
	if m.inboxRight(it) != rightAsks || m.notThePersonsKey() {
		return false
	}
	m.Inbox.approvals.kept = &inboxKept{
		itemID: it.ID, shown: inboxShownKey(*it), what: what, machine: m.itemMachine(it.Host), request: it.RequestID, at: time.Now(),
		decision: decision, message: message, extra: extra,
	}
	m.answerAsk(&inboxConfirm{decision: inboxAskYes, itemID: it.ID, shown: m.Inbox.shown.since})
	m.cockpitTouch()
	return true
}

func (m *OS) inboxKeptFor(it *session.AttentionItem) *inboxKept {
	k := m.Inbox.approvals.kept
	if k == nil || k.itemID != it.ID || k.shown != inboxShownKey(*it) || time.Since(k.at) > inboxKeepFor {
		return nil
	}
	return k
}

func (m *OS) sendKept(r *machineRight) tea.Cmd {
	k := m.Inbox.approvals.kept
	if k == nil || k.machine != r.machine || !r.respond {
		return nil
	}
	it, ok := m.inboxItem(k.itemID)
	fresh := ok && m.inboxKeptFor(&it) != nil
	m.Inbox.approvals.kept = nil
	switch {
	case !ok:
		return nil
	case !fresh:
		m.refuseAnswer(it, "Not answered: this question changed or waited too long. Read it, then answer", "warning")
		return nil
	}
	m.Inbox.approvals.sent = k
	switch k.decision {
	case "":
		return m.inboxAnswerAskCmd(it, k.what, k.extra)
	case inboxKeptDismiss:
		return m.inboxDismissItem(it)
	}
	return m.inboxReplyCmdWith(it, k.decision, k.message)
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

func (m *OS) inboxAsksYes(it *session.AttentionItem) bool {
	c := m.Inbox.approvals.answer.confirm
	return c != nil && c.decision == inboxAskYes && c.itemID == it.ID
}

func (m *OS) farDetail(it *session.AttentionItem, inner int) []string {
	words := printableTitle(it.Summary)
	if s, ok := strings.CutSuffix(words, " here?"); ok && it.Access != nil {
		words = s + " on " + m.whereOf(it) + "?"
	}
	answers := ""
	if it.Access == nil && it.Kind == session.AttentionAsk {
		answers = "Answers: " + printableTitle(strings.Join(it.Options, ", "))
	}
	lines := indentedLines(inner, words)
	if !m.inboxAsksYes(it) {
		lines = indentedLines(inner, words, answers)
	} else if len(lines) > 2 {
		lines = append(lines[:1], "  "+chromekit.Ellipsis())
	}
	return append(append(lines, ""), m.farNote(it, inner)...)
}

func indentedLines(inner int, texts ...string) []string {
	var lines []string
	for _, text := range texts {
		if text == "" {
			continue
		}
		for _, l := range wrapPlain(text, max(inner, 8)) {
			lines = append(lines, "  "+l)
		}
	}
	return lines
}

func (m *OS) farNote(it *session.AttentionItem, inner int) []string {
	where := m.whereOf(it)
	first, then := "", ""
	switch k := m.inboxKeptFor(it); m.inboxRight(it) {
	case rightOnlyThere:
		first = "Only a tuios on " + where + " can answer this. Open tuios on " + where + "."
		if it.Access != nil {
			first += " A message there names the key that opens the request."
		}
	case rightRefused:
		first = "You said No on " + where + ", so this machine may not answer. To change it, open tuios on " + where + " and go to Settings, Daemon, Access."
		then = m.inboxRefusalText(it)
	case rightAsks:
		switch {
		case k == nil:
			first = "The first time, " + where + " asks you if this machine may answer."
		case m.inboxAsksYes(it):
			first, then = "Your answer: "+k.what, "First, "+where+" asks you if this machine may answer."
			if !m.opensThere(it) {
				then += " Press enter, then say Yes in tuios on " + where + "."
			}
		default:
			first = "Your answer waits: " + k.what + ". It goes when you say Yes on " + where + ". To drop it, press the answer again, then esc."
		}
	}
	return indentedLines(inner, first, then)
}

func (m *OS) inboxIsOwnAsk(it *session.AttentionItem) bool {
	if it.Access == nil || it.Access.Kind != session.AccessMachine {
		return false
	}
	name := m.rightFor(m.itemMachine(it.Host)).name
	return name != "" && strings.EqualFold(it.Access.Machine, name)
}

func (m *OS) inboxHidden(it *session.AttentionItem) bool {
	return m.inboxFar(it) && (it.Given != nil || m.inboxIsOwnAsk(it) && it.Access.Access == config.LinkAllowRespond)
}

func clientInPane() bool {
	return os.Getenv(envvars.PaneID) != "" || os.Getenv(envvars.WindowID) != ""
}

func (m *OS) thereHost(it *session.AttentionItem) (h federation.Host, ok bool) {
	if m.UserConfig == nil || m.DaemonClient == nil || m.DaemonClient.Served || clientInPane() {
		return h, false
	}
	machine := m.itemMachine(it.Host)
	for _, h := range session.HostsFromConfig(m.UserConfig) {
		if h.Name == machine {
			return h, h.Addr != "" && h.Transport != federation.TransportTRP
		}
	}
	return h, false
}

func (m *OS) opensThere(it *session.AttentionItem) bool {
	_, ok := m.thereHost(it)
	return ok
}

func (m *OS) openYes(it *session.AttentionItem, id string) tea.Cmd {
	h, ok := m.thereHost(it)
	if !ok || id == "" {
		return nil
	}
	args, err := h.OpenArgs("access", "answer", id, "--here", h.Name)
	if err != nil {
		return nil
	}
	c := m.editorCommand(exec.Command(federation.SSHBinary(), args...)) //nolint:gosec // the argv is the person's own [hosts] table
	return tea.Sequence(m.releaseHostPixelMouse(), m.execProcess(c, func(err error) tea.Msg {
		return inboxThereMsg(func(m *OS) tea.Cmd {
			if where := m.whereOf(it); err != nil {
				m.refuseAnswer(*it, "The question did not open on "+where+". Open tuios on "+where+" and say Yes there", "error")
			}
			m.staleRights()
			if m.inboxRight(it) == rightAsks {
				return m.requestYes(it, true)
			}
			return m.InboxRightsFetch()
		})
	}))
}

func (m *OS) requestYes(it *session.AttentionItem, after bool) tea.Cmd {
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
		return inboxThereMsg(func(m *OS) tea.Cmd {
			if err != nil {
				m.refuseAnswer(*it, "The question did not reach "+printableTitle(machine)+": "+inboxActErr(err, machine), "error")
				return nil
			}
			m.rightFor(machine).asked = status
			if status == session.AccessRefused {
				m.Inbox.approvals.kept = nil
			}
			m.staleRights()
			m.inboxChanged()
			m.cockpitTouch()
			if status == session.AccessOpen && !after {
				if cmd := m.openYes(it, id); cmd != nil {
					return cmd
				}
			}
			return m.InboxRightsFetch()
		})
	}
}

func (m *OS) onlyUndo(it session.AttentionItem) bool {
	if it.Given == nil {
		return false
	}
	m.ShowNotification("This line has no pane. Press 1 to take the access back.", "info", m.Settings.NotificationDuration)
	return true
}

func (m *OS) inboxUndoGiven(given *session.AccessGiven) tea.Cmd {
	if m.refuseRemoteAnswer("Undo") || !m.inboxCanAct("Undo") {
		return nil
	}
	nonce, ok := m.signedNonce()
	if !ok {
		return nil
	}
	call := m.inboxCaller()
	return func() tea.Msg {
		_, err := call("remove-access", map[string]any{"id": given.ID, "human_nonce": nonce}, accessAskTimeout)
		return inboxThereMsg(func(m *OS) tea.Cmd {
			if err != nil {
				m.ShowNotification("The access was not removed. "+verbErrorSentence(err), "error", m.Settings.NotificationErrorDuration)
				return nil
			}
			m.ShowNotification(printableTitle(given.Machine)+" may not answer agents here now", "success", m.Settings.NotificationDuration)
			return nil
		})
	}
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
