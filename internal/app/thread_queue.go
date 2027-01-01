package app

import (
	"errors"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const queueMoved = "The queue changed. Nothing is sent or deleted."

func turnError(err error) string {
	v, ok := errors.AsType[*session.VerbCallError](err)
	if !ok {
		return "The agent did not confirm delivery. Check the pane before you send again."
	}
	switch v.Code {
	case session.ErrVerbTimeout, session.ErrVerbHostUnreachable, session.ErrVerbInternal:
		return "The agent did not confirm delivery. Check the pane before you send again."
	case session.ErrVerbNotReady, session.ErrVerbUnknownVerb:
		return "This agent cannot take a message during a turn."
	case session.ErrVerbInvalidParams:
		if strings.Contains(v.Message, "has no parameter") {
			return "The daemon does not support this action. Update tuios."
		}
	case session.ErrVerbConditionFailed:
		if v.Hint != nil && v.Hint.Param == "id" {
			return queueMoved
		}
	}
	return strings.TrimSuffix(echoRefusal(err), ".") + "."
}

func (e *replyEcho) actionable() bool { return e.state == echoQueued && e.id != "" && !e.busy }
func (e *replyEcho) plain() bool      { return !e.preview && len(e.parts) == 0 }
func (e *replyEcho) number() string   { return strconv.FormatUint(e.n, 10) }

func (m *OS) CockpitQueueKey(key string, next bool) (tea.Cmd, bool) {
	ec := &m.Inbox.echoes
	if !next && ec.selected == 0 {
		return nil, false
	}
	t := m.cockpitThread()
	if t == nil || !m.threadShown() || m.cockpitTab() != "Thread" {
		ec.selected = 0
		return nil, false
	}
	var rows []*replyEcho
	at := -1
	for _, e := range ec.list {
		if e.key == t.key && e.actionable() {
			if e.n == ec.selected {
				at = len(rows)
			}
			rows = append(rows, e)
		}
	}
	if next && len(rows) > 0 {
		e := rows[(at+1)%len(rows)]
		ec.selected = e.n
		for i, hit := range t.hits {
			if strings.HasPrefix(hit, "waiting:"+e.number()+":") {
				up := len(t.hits) - 1 - i
				if t.actRow {
					up++
				}
				t.follow.Scroll(up - t.follow.Up)
				break
			}
		}
		m.echoChanged(t.key)
		return nil, true
	}
	ec.selected = 0
	m.echoChanged(t.key)
	if at < 0 {
		return nil, false
	}
	switch key {
	case "esc":
		return nil, true
	case "s", "e", "x":
		action := map[string]string{"s": "now", "e": "edit", "x": "cancel"}[key]
		return m.echoAction("echo:" + action + ":" + rows[at].number())
	}
	return nil, false
}

func (m *OS) changeEcho(e *replyEcho, what, nonce, text string) tea.Cmd {
	if !e.actionable() {
		return nil
	}
	if what != "cancel" && !e.plain() {
		m.ShowNotification("Only the full text of a message can be edited or sent now.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	ec := &m.Inbox.echoes
	ec.selected = 0
	m.echoChanged(e.key)
	if a, ok := m.cockpitAgent(); ok {
		if agentKey(a) != e.key {
			return nil
		}
		if what == "now" && (a.State == "needs_input" || a.DraftHeld) {
			m.ShowNotification(heldReply(a), "warning", m.Settings.NotificationDuration)
			return nil
		}
	}
	if what == "edit" {
		if d := m.Inbox.reply.drafts[inboxDraftKey(e.session, e.window)]; m.InboxReplyOpen() || d != nil && !d.Empty() {
			m.ShowNotification("Clear the current draft before you edit this message.", "warning", m.Settings.NotificationDuration)
			return nil
		}
		m.InboxAgentsReply()
		if ed := m.Inbox.reply.editor; ed != nil {
			ed.edit, ed.editOriginal = e.id, e.text
			ed.comp.ReplaceText(e.text)
		}
		return nil
	}
	var call inboxVerbCall
	params := map[string]any{"session": e.session, "window": e.window, "human_nonce": nonce}
	verb := "cancel-queued"
	switch what {
	case "now":
		call = m.callerOn(e.host)
		verb = "steer-agent"
		params = turnParams(e.session, e.window, e.harness, e.text, nonce)
		params["queued_id"] = e.id
	case "save":
		call = m.callerOn(e.host)
		verb = "queue-prompt"
		params["replace_id"], params["original"], params["text"] = e.id, e.text, text
		params["expect"] = sawAgent(e.harness)
	case "cancel":
		call = m.queueCaller(e.host)
		params["id"] = e.id
		if e.host != "" {
			params["host"] = e.host
		}
	default:
		return nil
	}
	e.busy = true
	n := e.n
	return func() tea.Msg {
		_, err := call(verb, params, inboxReplyTimeout)
		return echoActionMsg{n: n, action: what, text: text, err: err}
	}
}

func (m *OS) saveEchoEdit(ed *inboxReplyEditor, text string) tea.Cmd {
	if ed.comp.Blocks() > 0 || len(text) > inboxReplyMax {
		ed.comp.SetNotice("Use plain text up to 16 KB. Remove images and paste blocks.")
		return nil
	}
	nonce := m.inboxNonce()
	if nonce == "" {
		ed.comp.SetNotice(m.noNonceText())
		return nil
	}
	for _, e := range m.Inbox.echoes.list {
		if e.id == ed.edit && e.host == ed.host && e.session == ed.session && e.window == ed.window && e.actionable() && e.text == ed.editOriginal {
			cmd := m.changeEcho(e, "save", nonce, text)
			if cmd != nil {
				m.InboxReplyCancel()
			}
			return cmd
		}
	}
	ed.comp.SetNotice(queueMoved)
	return nil
}

func (m *OS) applyEchoAction(msg echoActionMsg) {
	ec := &m.Inbox.echoes
	for i, e := range ec.list {
		if e.n != msg.n || !e.busy {
			continue
		}
		e.busy = false
		m.echoChanged(e.key)
		if msg.err != nil {
			words := turnError(msg.err)
			if msg.action == "save" {
				if !m.InboxReplyOpen() && m.cockpitThread() != nil && m.cockpitThread().key == e.key {
					m.changeEcho(e, "edit", "", "")
					if ed := m.Inbox.reply.editor; ed != nil && ed.edit == e.id {
						ed.comp.ReplaceText(msg.text)
						ed.comp.SetNotice(words)
					}
				}
			} else if msg.action == "now" {
				if v, ok := errors.AsType[*session.VerbCallError](msg.err); ok && v.Code == session.ErrVerbNotReady {
					words += " The message stays in the queue."
				}
			}
			m.ShowNotification(words, "error", m.Settings.NotificationDuration*2)
			return
		}
		switch msg.action {
		case "save":
			e.text = msg.text
			m.rememberInboxReply(e.id, inboxSentReply{text: e.text})
			m.ShowNotification("Message updated", "info", m.Settings.NotificationDuration)
		case "now":
			e.state, e.typedAt = echoTyped, time.Now()
			m.Inbox.reply.forgetSent(e.id)
			m.echoTake(m.Inbox.threads.byKey[e.key])
			m.ShowNotification("Sent to "+e.who, "success", m.Settings.NotificationDuration)
		case "cancel":
			ec.list = append(ec.list[:i], ec.list[i+1:]...)
			m.Inbox.reply.forgetSent(e.id)
			m.ShowNotification("Message removed", "info", m.Settings.NotificationDuration)
		}
		return
	}
}

func (m *OS) echoHeading(l ckLook, e *replyEcho, width int) ckLine {
	why := "Waits until the agent stops work"
	if a, ok := m.cockpitAgent(); ok && agentKey(a) == e.key && a.State == "needs_input" {
		why = "Waits until you answer the agent"
	}
	if width < len(why)+15 {
		why = "Queued"
	}
	ln := ckLine{label: true, segs: []ckSeg{{t: "You", fg: l.pal.AccentBright, attrs: ckBold}, {t: "  " + e.at.Format("15:04") + "   " + why, fg: l.pal.FgDim}}}
	if !e.busy && width < 36 {
		key := m.inboxKeyOr(config.ActionInboxQueue, "Q")
		hint := key + " select"
		if m.Inbox.echoes.selected == e.n {
			hint = key + " next"
		}
		ln.right = []ckSeg{{t: hint, fg: l.pal.FgDim}}
	}
	return ln
}

type echoButton struct{ key, label, action string }

var echoActions = []echoButton{{"s", "Send now", "now"}, {"e", "Edit", "edit"}, {"x", "Remove", "cancel"}}

func echoLayout(mode string, width int) ([]echoButton, int) {
	buttons := echoActions
	if strings.Contains(mode, "partial") {
		buttons = buttons[2:]
	}
	gap := 2
	if width < 38 {
		gap = 1
	}
	return buttons, gap
}

func (m *OS) echoButtons(l ckLook, e *replyEcho, width int) ckLine {
	ln := ckLine{indent: 3}
	if e.busy {
		ln.segs = []ckSeg{{t: "Please wait", fg: l.pal.FgDim}}
		return ln
	}
	mode := ""
	if !e.plain() {
		mode = "partial"
	}
	selected := m.Inbox.echoes.selected == e.n
	if selected {
		mode += "selected"
	}
	ln.hit = "waiting:" + e.number() + ":" + mode
	buttons, gap := echoLayout(mode, width)
	for i, b := range buttons {
		if i > 0 {
			ln.segs = append(ln.segs, ckSeg{t: strings.Repeat(" ", gap)})
		}
		if selected {
			ln.segs = append(ln.segs, ckSeg{t: b.key + " ", fg: l.pal.Fg, attrs: ckBold})
		}
		ln.segs = append(ln.segs, ckSeg{t: b.label, fg: chromekit.Readable(l.pal.AccentBright, l.canvas), attrs: ckBold})
	}
	key := m.inboxKeyOr(config.ActionInboxQueue, "Q")
	hint := key + " select"
	if selected {
		hint = key + " next   esc back"
	}
	if width >= 36 && width >= ckWidth(ln.segs...)+len(hint)+6 {
		ln.segs = append(ln.segs, ckSeg{t: "   " + hint, fg: l.pal.FgDim})
	}
	return ln
}

func echoHits(hits []ckHit, id string, x0, edge, y int) []ckHit {
	n, mode, _ := strings.Cut(id, ":")
	buttons, gap := echoLayout(mode, edge-x0)
	x := x0 + 3
	for _, b := range buttons {
		end := x + len(b.label)
		if strings.Contains(mode, "selected") {
			end += 2
		}
		if end <= edge {
			hits = append(hits, ckHit{x0: x, x1: end, y0: y, y1: y + 1, kind: ckHitAction, action: "echo:" + b.action + ":" + n})
		}
		x = end + gap
	}
	return hits
}
