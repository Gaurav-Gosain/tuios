package phone

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Alert is what a notification says about a request, in the words of the
// screens, and the answers it takes.
type Alert struct {
	Title, Body string
	Actions     []AlertAction
}

// AlertAction is a button of an Alert.
type AlertAction struct {
	ID, Label string
	// Hint is set when the button takes text. It says what to write.
	Hint string
	// Refuses marks an answer that refuses the request.
	Refuses bool
}

const (
	alertAllow  = "allow"
	alertDeny   = "deny"
	alertReason = "reason"
	alertText   = "text"
	alertAsk    = "ask-"
	alertChoose = "choose-"

	alertButtons = 3
)

// Alerts reports whether an Inbox item gets a notification: it waits for the
// person to answer an agent.
func Alerts(it *dc.AttentionItem) bool {
	return it != nil && appui.NeedsItem(it) &&
		slices.Contains([]string{dc.AttentionApproval, dc.AttentionPlan, dc.AttentionAsk, dc.AttentionQuestion}, it.Kind)
}

// AlertReads reports whether AlertFor needs the prompt of the item's pane.
func AlertReads(it *dc.AttentionItem) bool { return asksInPane(it) }

// AlertFor is the notification about r. p is the prompt of its pane, nil when
// the app did not read it. cut says that the request came shortened, so that
// the notification cannot offer to allow it. A risky, long or shortened
// request is refused from the notification and allowed only in the app.
func AlertFor(r Row, p *dc.Prompt, cut bool) Alert {
	it := r.Item
	title, cmd := Decision(it)
	al := Alert{Title: r.Name() + " asks", Body: strings.TrimSpace(it.Summary)}
	add := func(id, label, hint string, refuses bool) {
		al.Actions = append(al.Actions, AlertAction{ID: id, Label: label, Hint: hint, Refuses: refuses})
	}
	say := func(line string) { al.Body = strings.TrimSpace(al.Body + "\n" + line) }
	refuse := func() {
		add(alertDeny, "Reject", "", true)
		add(alertReason, "Reject with reason", "Reject and say why", true)
	}
	look := cut || reviewFirst(it)
	switch {
	case appui.AnsweredThere(it):
		say("Answer this on " + r.Machine + ".")
	case isPlan(it):
		al.Title = r.Name() + ": approve this plan?"
		say("Open tuios to approve it.")
		add(alertDeny, "Keep planning", "", true)
		add(alertReason, "Keep planning with reason", "Keep planning and say why", true)
	case isAsk(it):
		if len(it.Options) > alertButtons {
			say("Open tuios to see the " + itoa(len(it.Options)) + " answers.")
			break
		}
		for i, o := range it.Options {
			add(alertAsk+itoa(i), o, "", false)
		}
	case heldItem(it) && it.Kind == dc.AttentionApproval:
		al.Title, al.Body = r.Name()+": "+title, cmd
		switch {
		case risky(it):
			say("This matches a risk rule: " + strings.Join(it.Risk, ", ") + ". Open tuios to allow it.")
		case isHeldEdit(it):
			say("Open tuios to see the change and allow it.")
		case look:
			say("Open tuios to see all of it and allow it.")
		case len(it.Options) == 0 || slices.Contains(it.Options, dc.DecideOnce):
			add(alertAllow, "Allow once", "", false)
		}
		refuse()
	case asksInPane(it):
		al.paneAlert(r, p, look, title, cmd, say, add)
	default:
		say(openPaneToAnswer + ".")
	}
	return al
}

// HeldTo is al on a machine that gives this device rights. It has no buttons
// when the device may not answer there, and says so.
func (al Alert) HeldTo(machine string, rights Rights) Alert {
	if missing := rights.Missing("respond"); len(al.Actions) > 0 && len(missing) > 0 {
		al.Actions = nil
		al.Body = strings.TrimSpace(al.Body + "\n" + deniedTitle(machine, missing))
	}
	return al
}

func (al *Alert) paneAlert(r Row, p *dc.Prompt, look bool, title, cmd string, say func(string), add func(id, label, hint string, refuses bool)) {
	it := r.Item
	question := it.Kind == dc.AttentionQuestion
	if !question {
		al.Title, al.Body = r.Name()+": "+title, cmd
	}
	if p == nil {
		return
	}
	if !p.Found || p.PromptID == "" {
		say(openPaneToAnswer + ".")
		return
	}
	if !question {
		switch {
		case risky(it):
			say("This matches a risk rule: " + strings.Join(it.Risk, ", ") + ". Open tuios to allow it.")
		case look:
			say("Open tuios to see all of it and allow it.")
		case p.Offers(answerApprove):
			add(alertAllow, "Allow once", "", false)
		}
		if p.Offers(answerDeny) {
			add(alertDeny, "Reject", "", true)
		}
		if len(al.Actions) == 0 && !look {
			say(openPaneToAnswer + ".")
		}
		return
	}
	if m := strings.TrimSpace(p.Message); m != "" {
		al.Body = m
	}
	text := p.Offers(answerText)
	var opts []dc.PromptOption
	if p.Offers(answerChoose) {
		for _, o := range p.Options {
			if !text || !strings.HasPrefix(strings.ToLower(o.Label), "write-in") {
				opts = append(opts, o)
			}
		}
	}
	room := alertButtons
	if text {
		room--
	}
	switch {
	case risky(it):
		say("This matches a risk rule: " + strings.Join(it.Risk, ", ") + ". Open tuios to answer.")
		return
	case len(opts) > room:
		say("Open tuios to see the " + itoa(len(opts)) + " answers.")
	default:
		for _, o := range opts {
			add(alertChoose+strconv.Itoa(o.N), o.Label, "", false)
		}
	}
	if text {
		add(alertText, "Answer", "Answer "+r.Name(), false)
	}
	if len(opts) == 0 && !text {
		say(openPaneToAnswer + ".")
	}
}

// AnswerAlert sends the answer of the button id of AlertFor(r, p, cut). It
// sends nothing that the notification did not offer.
func AnswerAlert(b Backend, r Row, p *dc.Prompt, cut bool, id, text string) error {
	al := AlertFor(r, p, cut)
	i := slices.IndexFunc(al.Actions, func(x AlertAction) bool { return x.ID == id })
	text = strings.TrimSpace(text)
	if i < 0 || al.Actions[i].Hint != "" && text == "" {
		return ErrOpenPane
	}
	it := *r.Item
	switch {
	case heldItem(&it) && isAsk(&it):
		return b.AnswerAsk(r.Machine, it, al.Actions[i].Label)
	case heldItem(&it):
		d := dc.ApprovalReply{Decision: dc.DecideDeny}
		switch id {
		case alertAllow:
			d.Decision = dc.DecideOnce
		case alertReason:
			d.Message = text
		}
		return b.Decide(r.Machine, it, d)
	}
	ans := dc.PromptAnswer{PromptID: p.PromptID, Risk: it.Risk}
	switch {
	case id == alertAllow:
		ans.Action = answerApprove
	case id == alertDeny:
		ans.Action = answerDeny
	case id == alertText:
		ans.Action, ans.Value = answerText, text
	default:
		ans.Action, ans.Value = answerChoose, strings.TrimPrefix(id, alertChoose)
	}
	res, err := b.Answer(r.Machine, r.Session(), r.Window(), ans)
	if err == nil && res.Stuck() {
		return ErrOpenPane
	}
	return err
}

type wanted struct {
	r  Row
	at time.Time
}

const wantFor = 20 * time.Second

// OpenAlert opens what a notification is about: the live request, or the
// Inbox when r has no item. It waits for a machine that still connects. It is
// safe on any goroutine.
func (a *App) OpenAlert(r Row) {
	a.pending <- func() {
		a.SetTab(TabInbox)
		a.searching, a.query = false, ""
		a.want = nil
		if r.Item != nil {
			a.want = &wanted{r: r, at: a.now()}
		}
	}
	a.redraw()
}

func (a *App) openWanted(c *ui.Context) {
	w := a.want
	if w == nil {
		return
	}
	m := a.machineOf(w.r.Machine)
	if m != nil && m.Up() && m.State.Fresh() {
		a.want = nil
		live, ok := a.liveRow(w.r)
		if !ok {
			a.toast, a.toastAt = "This request is closed.", a.now()
			return
		}
		it := live.Item
		for i := range m.State.Agents {
			if ag := m.State.Agents[i]; it.Window != "" && ag.Session == it.Session && ag.Window == it.Window {
				live.Agent, live.State = &ag, ag.State
			}
		}
		live.Since = it.Since
		if asksInPane(it) && live.Harness() != "" {
			a.openTalk(talkRoute(live))
			return
		}
		a.OpenItem(live)
		return
	}
	if m == nil || m.Status.State == dc.TransportDown || a.now().Sub(w.at) > wantFor {
		a.want = nil
		words := w.r.Machine + " is not connected. The request shows in the Inbox when it connects."
		if m == nil {
			words = w.r.Machine + " is not paired with this device."
		}
		a.toast, a.toastAt = words, a.now()
		return
	}
	a.toast, a.toastAt = "Connecting to "+w.r.Machine, a.now()
	c.After(time.Second)
}

const viewMark = "\x01"

func seenKey(machine, id string) string { return machine + "\x00" + id }

func (a *App) lookedAt() {
	now := a.judging[:0]
	covered := a.ask != nil || a.jump != nil || a.restore != nil
	for _, m := range a.snap.Machines {
		for i := range m.State.Items {
			it := &m.State.Items[i]
			if !Alerts(it) {
				continue
			}
			k := seenKey(m.Name, it.ID)
			on := a.litRows[k]
			for name, f := range a.surfaces {
				if f.frame == a.frame && strings.HasPrefix(f.sig, k+"\x00") && (a.sheet == nil || name == "sheet") {
					on = true
				}
			}
			on = on && !covered || it.Window != "" && a.inView[Route{Machine: m.Name, Session: it.Session, Window: it.Window}.key()]
			if on {
				k += "\x00on"
			}
			now = append(now, k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(a.inView)) {
		now = append(now, viewMark+k)
	}
	a.judging = now
	if old := a.judged.Load(); old != nil && slices.Equal(*old, now) {
		return
	}
	kept := slices.Clone(now)
	a.judged.Store(&kept)
	if a.Hooks.Looked != nil {
		a.Hooks.Looked()
	}
}

// OnScreen reports whether a request is on the screen, as the last frame drew
// it. known is false for a request that no frame has seen. It is safe on any
// goroutine.
func (a *App) OnScreen(machine, id string) (on, known bool) {
	list := a.judged.Load()
	if list == nil {
		return false, false
	}
	k := seenKey(machine, id)
	if slices.Contains(*list, k+"\x00on") {
		return true, true
	}
	return false, slices.Contains(*list, k)
}

// LooksAt reports whether a pane or the conversation of its agent is on the
// screen, as the last frame drew it. It is safe on any goroutine.
func (a *App) LooksAt(machine, session, window string) bool {
	list := a.judged.Load()
	return list != nil && window != "" && slices.Contains(*list, viewMark+Route{Machine: machine, Session: session, Window: window}.key())
}

func (a *App) litRow(c *ui.Context, el ui.Element, r Row) {
	if r.Item == nil || a.tab != TabInbox || a.top() != nil || a.sheet != nil {
		return
	}
	_, h := c.Size()
	b := el.LayoutBounds()
	if b.H == 0 {
		c.Invalidate()
	}
	if b.H == 0 || b.Y+b.H/2 > 0 && b.Y+b.H/2 < h {
		a.litRows[seenKey(r.Machine, r.Item.ID)] = true
	}
}
