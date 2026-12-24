package phone

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	answerApprove = "approve"
	answerAlways  = "approve_always"
	answerDeny    = "deny"
	answerSkip    = "skip"
	answerChoose  = "choose"
	answerText    = "text"
)

const (
	askEvery  = 5 * time.Second
	askSettle = 700 * time.Millisecond
	askDone   = 15 * time.Second
	askNote   = 6 * time.Second
)

const largeTextWidth = 330

const (
	openPaneToAnswer = "Open the pane to answer"
	pressAgain       = "Press again to allow"
)

type askView struct {
	sig     string
	gen     int
	busy    bool
	loaded  bool
	at      time.Time
	prompt  *dc.Prompt
	held    *dc.Approval
	err     string
	readErr string
	failed  time.Time
	flying  string
	done    string
	doneAt  time.Time
	stuck   string
	touched uint64
}

type askSurface struct {
	sig   string
	frame uint64
	swap  time.Time
}

func askSig(r Row) string {
	if r.Item == nil {
		return ""
	}
	it := r.Item
	return strings.Join([]string{r.Machine, it.ID, it.Kind, it.RequestID, it.Summary, it.PlanSHA}, "\x00")
}

func heldItem(it *dc.AttentionItem) bool { return it != nil && it.RequestID != "" }

func asksInPane(it *dc.AttentionItem) bool {
	return it != nil && it.RequestID == "" && it.Window != "" && it.Host == "" && it.SnoozedUntil == 0 &&
		(it.Kind == dc.AttentionApproval || it.Kind == dc.AttentionQuestion)
}

func isHeldEdit(it *dc.AttentionItem) bool { return heldItem(it) && it.HeldEdit }
func isPlan(it *dc.AttentionItem) bool     { return heldItem(it) && it.Kind == dc.AttentionPlan }
func isAsk(it *dc.AttentionItem) bool {
	return heldItem(it) && it.Kind == dc.AttentionAsk && it.Secret == nil && it.Upgrade == nil && len(it.Plugin) == 0
}

func waitsForAnswer(it *dc.AttentionItem) bool {
	return it != nil && it.SnoozedUntil == 0 && (heldItem(it) || asksInPane(it))
}

func (a *App) askOf(r Row) *askView {
	k, sig := r.Key(), askSig(r)
	v := a.asks[k]
	if v == nil || v.sig != sig {
		gen := 0
		if v != nil {
			gen = v.gen + 1
		}
		v = &askView{sig: sig, gen: gen}
		a.asks[k] = v
	}
	v.touched = a.frame
	if v.done != "" && a.now().Sub(v.doneAt) > askDone {
		v.done = ""
	}
	return v
}

func (a *App) dropAsks() {
	for k, v := range a.asks {
		if v.touched+600 < a.frame && v.flying == "" {
			delete(a.asks, k)
		}
	}
}

func (a *App) readAsk(c *ui.Context, r Row, v *askView) {
	m := a.machineOf(r.Machine)
	if v.busy || v.flying != "" || v.done != "" || m == nil || !m.Up() {
		return
	}
	if v.loaded && heldItem(r.Item) {
		return
	}
	if !v.at.IsZero() {
		if left := askEvery - a.now().Sub(v.at); left > 0 {
			c.After(left)
			return
		}
	}
	it := *r.Item
	if !asksInPane(&it) && (!heldItem(&it) || isAsk(&it)) {
		return
	}
	v.busy, v.at = true, a.now()
	go func() {
		var p dc.Prompt
		var h dc.Approval
		var err error
		if heldItem(&it) {
			h, err = a.B.Approval(r.Machine, it.RequestID)
		} else {
			p, err = a.B.Prompt(r.Machine, it.Session, it.Window)
		}
		a.pending <- func() {
			v.busy = false
			if err != nil {
				if !v.loaded {
					v.readErr = "The app cannot read this request. " + answerWords(r.Machine, err)
				}
				return
			}
			v.loaded, v.readErr = true, ""
			if heldItem(&it) {
				v.held = &h
				return
			}
			if v.prompt == nil || v.prompt.PromptID != p.PromptID {
				if v.prompt != nil {
					a.swapped(v.sig)
				}
				v.stuck, v.err = "", ""
			}
			v.prompt = &p
		}
		a.redraw()
	}()
}

func (a *App) swapped(sig string) {
	for _, f := range a.surfaces {
		if f.sig == sig {
			f.swap = a.now()
		}
	}
}

func (a *App) surface(c *ui.Context, name, sig string) (armed, swapped bool) {
	f := a.surfaces[name]
	if f == nil {
		f = &askSurface{}
		a.surfaces[name] = f
	}
	if f.sig != sig {
		if f.sig != "" && f.frame+1 >= a.frame {
			f.swap = a.now()
		} else {
			f.swap = time.Time{}
		}
		f.sig = sig
	}
	f.frame = a.frame
	if f.swap.IsZero() {
		return true, false
	}
	since := a.now().Sub(f.swap)
	if since < askSettle {
		c.After(askSettle - since)
	}
	if since < askNote {
		c.After(askNote - since)
	}
	return since >= askSettle, since < askNote
}

type askButton struct {
	id, label string
	n         string
	kind      int
	run       func()
}

func (a *App) askButtons(r Row, v *askView) []askButton {
	it := r.Item
	reply := func(id, label, words string, kind int, d dc.ApprovalReply) askButton {
		return askButton{id: id, label: label, kind: kind, run: func() { a.decide(r, v, id, d, words, "") }}
	}
	once, deny := dc.ApprovalReply{Decision: dc.DecideOnce}, dc.ApprovalReply{Decision: dc.DecideDeny}
	always := dc.ApprovalReply{Decision: dc.DecideAlways}
	offers := func(d string) bool {
		return len(it.Options) == 0 && d != dc.DecideAlways || slices.Contains(it.Options, d)
	}
	var out []askButton
	switch {
	case isAsk(it):
		for i, o := range it.Options {
			kind := btnSecondary
			out = append(out, askButton{id: "ask-" + itoa(i), label: o, n: itoa(i + 1), kind: kind, run: func() {
				a.answer(r, v, "ask-"+itoa(i), "Answered "+r.Name(), "", "", func() error { return a.B.AnswerAsk(r.Machine, *it, o) })
			}})
		}
	case isPlan(it):
		if v.held != nil {
			once.PlanSHA, always.PlanSHA = v.held.PlanSHA, v.held.PlanSHA
			out = append(out, reply("once", "Approve", "Approved the plan of "+r.Name(), btnPrimary, once))
			if offers(dc.DecideAlways) && !risky(it) {
				out = append(out, reply("always", "Approve, accept edits", "Approved the plan of "+r.Name(), btnSecondary, always))
			}
		}
		out = append(out, reply("deny", "Keep planning", r.Name()+" keeps planning", btnSecondary, deny))
	case isHeldEdit(it):
		if v.held != nil && v.held.Edit != nil && offers(dc.DecideOnce) {
			once.EditSHA = v.held.EditSHA
			out = append(out, reply("once", "Allow once", "Allowed once for "+r.Name(), btnPrimary, once))
		}
		out = append(out, reply("deny", "Reject", "Rejected the request from "+r.Name(), btnDanger, deny))
	case appui.Answerable(it):
		if offers(dc.DecideOnce) {
			out = append(out, reply("once", "Allow once", "Allowed once for "+r.Name(), btnPrimary, once))
		}
		if offers(dc.DecideAlways) && len(it.AlwaysScope) > 0 && !risky(it) {
			out = append(out, reply("always", "Always allow "+alwaysWords(it.AlwaysScope[0])+" here", "Allowed matching commands for "+r.Name(), btnSecondary, always))
		}
		out = append(out, reply("deny", "Reject", "Rejected the request from "+r.Name(), btnDanger, deny))
	case asksInPane(it) && v.prompt != nil && v.prompt.Found && v.stuck == "":
		out = a.promptButtons(r, v)
	}
	return out
}

func (a *App) promptButtons(r Row, v *askView) []askButton {
	p := *v.prompt
	who := r.Name()
	var out []askButton
	add := func(action, value, label, words string, kind int) {
		if !p.Offers(action) {
			return
		}
		id := action + value
		b := askButton{id: id, label: label, kind: kind, run: func() {
			a.press(r, v, id, dc.PromptAnswer{Action: action, Value: value, PromptID: p.PromptID}, words, "", "")
		}}
		if action == answerChoose {
			b.n = value
		}
		out = append(out, b)
	}
	if r.Item.Kind == dc.AttentionQuestion && p.Offers(answerChoose) {
		for _, o := range p.Options {
			if p.Offers(answerText) && strings.HasPrefix(strings.ToLower(o.Label), "write-in") {
				continue
			}
			n := strconv.Itoa(o.N)
			add(answerChoose, n, o.Label, "Chose option "+n+" for "+who, btnSecondary)
		}
	} else {
		label, words := "Always allow", "Allowed matching commands for "+who
		if p.Harness == "antigravity" {
			label, words = "Allow in this chat", "Allowed matching commands in this chat for "+who
		}
		add(answerApprove, "", "Allow once", "Allowed once for "+who, btnPrimary)
		if !risky(r.Item) {
			add(answerAlways, "", label, words, btnSecondary)
		}
		add(answerDeny, "", "Reject", "Rejected the request from "+who, btnDanger)
	}
	add(answerSkip, "", "Skip", "Skipped the question from "+who, btnGhost)
	return out
}

func (a *App) press(r Row, v *askView, id string, ans dc.PromptAnswer, words, text, draft string) bool {
	if r.Item != nil {
		ans.Risk = r.Item.Risk
	}
	sess, win := r.Session(), r.Window()
	return a.answer(r, v, id, words, text, draft, func() error {
		res, err := a.B.Answer(r.Machine, sess, win, ans)
		if err == nil && res.Stuck() {
			return errStuck
		}
		return err
	})
}

func (a *App) decide(r Row, v *askView, id string, d dc.ApprovalReply, words, draft string) bool {
	it := *r.Item
	return a.answer(r, v, id, words, d.Message, draft, func() error { return a.B.Decide(r.Machine, it, d) })
}

var errStuck = errors.New("The prompt is still on the screen.")

// ErrOpenPane says that a prompt takes no such answer from the app.
var ErrOpenPane = errors.New("Open the pane to answer.")

// CanRetry reports whether an answer that gave err certainly did not reach its
// machine, so that the same answer may go again.
func CanRetry(err error) bool {
	if err == nil || dc.VerbReplyLost(err) || errors.Is(err, dc.ErrAnswerChanged) || errors.Is(err, dc.ErrNotPerson) || errors.Is(err, ErrOpenPane) || errors.Is(err, errStuck) {
		return false
	}
	if _, ok := errors.AsType[*dc.AnsweredError](err); ok {
		return false
	}
	return dc.VerbNotSent(err) || dc.VerbErrCode(err) == ""
}

// AnswerWords says in plain words why an answer did not go.
func AnswerWords(machine string, err error) string { return answerWords(machine, err) }

func (a *App) answer(r Row, v *askView, id, words, text, draft string, send func() error) bool {
	if v.flying != "" || v.done != "" || a.now().Sub(v.failed) < askSettle {
		return false
	}
	v.flying, v.err, v.stuck = id, "", ""
	a.riskyArm = ""
	if text != "" {
		a.flying[draft], a.draftsDue = text, true
	}
	go func() {
		err := send()
		a.pending <- func() {
			v.flying, v.at = "", time.Time{}
			if text != "" {
				delete(a.flying, draft)
			}
			if err == nil {
				v.done, v.doneAt = words, a.now()
				a.toast, a.toastAt = words, a.now()
				if a.sheet != nil && askSig(*a.sheet) == v.sig {
					a.sheet = nil
				}
				go a.B.Refresh()
				return
			}
			if text != "" {
				d := a.draft(draft)
				*d = joinWords(text, *d)
			}
			why := answerWords(r.Machine, err)
			v.failed = a.now()
			if errors.Is(err, errStuck) {
				v.stuck = errStuck.Error()
			} else {
				v.err = why
			}
			if live, ok := a.liveRow(r); !ok || askSig(live) != v.sig {
				a.toast, a.toastAt = why, a.now()
			}
			go a.B.Refresh()
		}
		a.redraw()
	}()
	return true
}

func answerWords(machine string, err error) string {
	if done, ok := errors.AsType[*dc.AnsweredError](err); ok {
		return "Another device answered first: " + answeredWord(done.Answer) + "."
	}
	ve, _ := errors.AsType[*dc.VerbCallError](err)
	switch {
	case errors.Is(err, errStuck):
		return errStuck.Error()
	case dc.VerbErrCode(err) == "prompt_changed", errors.Is(err, dc.ErrAnswerChanged):
		return "The question changed. Read it again. Nothing was sent."
	case dc.VerbReplyLost(err):
		return machine + " did not confirm the answer. Look at the pane before you answer again."
	case dc.VerbErrCode(err) == "risk_unacknowledged":
		return "The request matches one more risk rule now. Read it again. Nothing was sent."
	case dc.VerbErrCode(err) == "invalid_params" && ve.Hint != nil && ve.Hint.Param == "request_id":
		return "The agent does not wait for this answer now. Look at the pane."
	}
	return refusedWords(machine, "respond", err)
}

func answeredWord(d string) string {
	switch d {
	case dc.DecideOnce:
		return "allowed once"
	case dc.DecideAlways:
		return "always allowed"
	case dc.DecideDeny:
		return "rejected"
	}
	return d
}

func promptOf(v *askView) string {
	if v.prompt == nil {
		return ""
	}
	return v.prompt.PromptID
}

func menuLine(l string) bool {
	l = strings.TrimLeft(l, " \t│|❯›>▶→*")
	n := 0
	for n < len(l) && l[n] >= '0' && l[n] <= '9' {
		n++
	}
	return n > 0 && n < 3 && n < len(l) && (l[n] == '.' || l[n] == ')')
}

func promptText(p *dc.Prompt, question bool) string {
	lines := p.Detail
	if len(lines) == 0 {
		if question && len(p.Options) > 0 {
			return ""
		}
		lines = p.Lines
	}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if question && menuLine(l) {
			continue
		}
		out = append(out, strings.TrimRight(l, " "))
	}
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

func askTitle(r Row, v *askView) string {
	it := r.Item
	switch {
	case it == nil:
		return questionTitle(r)
	case isPlan(it):
		return "Approve this plan?"
	case it.Kind == dc.AttentionApproval:
		title, _ := Decision(it)
		return title
	case it.Kind == dc.AttentionQuestion && v.prompt != nil && v.prompt.Found && strings.TrimSpace(v.prompt.Message) != "":
		return strings.TrimSpace(v.prompt.Message)
	}
	return questionTitle(r)
}

func (a *App) askDetail(c *ui.Context, s *Style, r Row, v *askView) {
	it := r.Item
	mono := func(text string) {
		if strings.TrimSpace(text) == "" {
			return
		}
		ui.Box(c).Padding(14, 16).Radius(16).Background(s.Well).Children(func() {
			s.Mono(c, strings.ReplaceAll(text, "\t", "    "), s.Type.Command, s.Text).Wrap().Selectable()
		})
	}
	if it == nil {
		if r.State == dc.AgentErrored {
			mono(r.Line())
		}
		return
	}
	_, cmd := Decision(it)
	switch {
	case isPlan(it):
		if v.held != nil {
			a.markdown(c, s, v.held.Plan)
		}
	case isHeldEdit(it):
		if v.held != nil && v.held.Edit != nil {
			a.heldEdit(c, s, v.held.Edit)
		} else {
			mono(cmd)
		}
	case it.Kind == dc.AttentionApproval && heldItem(it):
		if v.held != nil && (len(v.held.Target) > len(cmd) || a.reviewingWorker(r)) {
			cmd = v.held.Target
		}
		mono(cmd)
	case asksInPane(it) && v.prompt != nil && v.prompt.Found:
		text := promptText(v.prompt, it.Kind == dc.AttentionQuestion)
		if text == "" && it.Kind == dc.AttentionApproval {
			text = cmd
		}
		if strings.TrimSpace(text) != strings.TrimSpace(askTitle(r, v)) {
			mono(text)
		}
	case it.Kind == dc.AttentionApproval:
		mono(cmd)
	}
	if line := sheetLine(r); line != "" && !isHeldEdit(it) {
		s.Txt(c, line, s.Type.RowLine, s.Text2).Wrap()
	}
	if len(it.AlwaysScope) > 0 && !risky(it) && slices.Contains(it.Options, dc.DecideAlways) && appui.Answerable(it) {
		s.Txt(c, "Always allow adds this rule: "+strings.Join(it.AlwaysScope, ", ")+".", s.Type.Meta, s.Text2).Wrap()
	}
	if risky(it) {
		s.Txt(c, "This action matches a risk rule: "+strings.Join(it.Risk, ", ")+".", s.Type.Meta, s.Err).Wrap()
		if v.held != nil {
			for _, h := range v.held.Risk {
				if h.Why != "" {
					s.Txt(c, h.Rule+": "+h.Why, s.Type.Meta, s.Text2).Wrap()
				}
			}
		}
	}
	if v.busy && !v.loaded {
		ui.Row(c.Key("reading")).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Size(14, 14)
			s.Txt(c, "Reading the request", s.Type.Meta, s.Text2)
		})
	}
}

func (a *App) heldEdit(c *ui.Context, s *Style, e *dc.HeldEdit) {
	side := func(key int, op, text string, bg ui.Color) {
		if text == "" {
			return
		}
		ui.Row(c.Key(key)).Padding(8, 12, 8, 10).Gap(8).AlignItems(ui.Start).Background(bg).Children(func() {
			s.Mono(c, op, s.Type.Terminal, s.Text2).Width(10).Shrink(0).Unselectable()
			s.Mono(c, strings.TrimSuffix(strings.ReplaceAll(text, "\t", "    "), "\n"), s.Type.Terminal, s.Text).Wrap().Selectable().Grow(1).Basis(0).MinWidth(0)
		})
	}
	ui.Column(c).Radius(16).Background(s.Well).Clip().Children(func() {
		s.Mono(c, e.Path, s.Type.Command, s.Text).Wrap().Padding(12, 14, 10, 14)
		for i, h := range e.Hunks {
			if i > 0 {
				ui.Box(c.Key("gap" + itoa(i))).Height(10)
			}
			side(2*i, "-", h.Old, s.Err.Alpha(0.13))
			side(2*i+1, "+", h.New, s.Ok.Alpha(0.13))
			if h.ReplaceAll {
				s.Txt(c, "This change replaces every match in the file.", s.Type.Meta, s.Text2).Wrap().Padding(8, 14)
			}
		}
	})
	if e.Tool == "Write" {
		s.Txt(c, "This writes the whole file.", s.Type.Meta, s.Text2).Wrap()
	}
}

func (a *App) askState(c *ui.Context, s *Style, r Row, v *askView, swapped bool) {
	m := a.machineOf(r.Machine)
	words, clr := "", s.Text2
	switch {
	case m == nil || !m.Up():
		words = r.Machine + " is not connected. You can answer when it connects again."
	case v.stuck != "":
		words, clr = v.stuck, s.Need
	case v.err != "":
		words, clr = v.err, s.Need
	case v.readErr != "":
		words, clr = v.readErr, s.Need
	case swapped:
		words, clr = "This is a new request.", s.Need
	case !a.mayAnswer(r, v):
		words = deniedTitle(r.Machine, []string{a.answerRight(r, v)})
	}
	if words != "" {
		s.Txt(c.Key("ask-state"), words, s.Type.Meta, clr).Wrap()
	}
}

func armsFirst(r Row, b askButton) bool {
	return risky(r.Item) && (strings.HasPrefix(b.id, "once") || strings.HasPrefix(b.id, answerApprove) || strings.HasPrefix(b.id, answerChoose))
}

func (a *App) askPress(r Row, b askButton, armed bool) {
	if !armed {
		return
	}
	if armsFirst(r, b) {
		if arm := askSig(r) + b.id; a.riskyArm != arm {
			a.riskyArm = arm
			return
		}
	}
	b.run()
}

func (a *App) needsPane(r Row, v *askView) bool {
	it := r.Item
	switch {
	case it == nil || r.Window() == "":
		return false
	case v.stuck != "":
		return true
	case asksInPane(it):
		return v.loaded && !v.prompt.Offers(answerText) && len(a.promptButtons(r, v)) == 0 || !v.loaded && v.readErr != ""
	case heldItem(it):
		return !isAsk(it) && it.Kind != dc.AttentionApproval && it.Kind != dc.AttentionPlan
	}
	return false
}

func (a *App) answerRight(r Row, v *askView) string {
	if a.needsPane(r, v) {
		return "write"
	}
	return "respond"
}

func (a *App) mayAnswer(r Row, v *askView) bool {
	return len(a.grantOf(r.Machine, a.answerRight(r, v)).Missing) == 0
}

func (a *App) askRow(c *ui.Context, s *Style, r Row, v *askView, armed bool, width float32) {
	m := a.machineOf(r.Machine)
	if m == nil || !m.Up() {
		return
	}
	if !a.mayAnswer(r, v) {
		if (a.needsPane(r, v) || len(a.askButtons(r, v)) > 0) && s.WrapPill(c.Key("allow"), howToAllow, btnSecondary).Clicked() {
			a.may(r.Machine, a.answerRight(r, v))
		}
		return
	}
	if a.needsPane(r, v) {
		if s.WrapPill(c.Key("pane"), openPaneToAnswer, btnPrimary).Clicked() {
			a.sheet = nil
			a.openPane(r.Machine, r.Session(), r.Window(), r.Name(), r.Harness())
		}
		return
	}
	btns := a.askButtons(r, v)
	if len(btns) == 0 {
		return
	}
	numbered := btns[0].n != ""
	room := func(b askButton) float32 {
		if armsFirst(r, b) {
			return max(pillWidth(b.label), pillWidth(pressAgain))
		}
		return pillWidth(b.label)
	}
	need := float32(-10)
	for _, b := range btns {
		need += room(b) + 10
	}
	wide := need <= width
	off := !armed || v.flying != "" || v.done != ""
	draw := func(b askButton) ui.Element {
		label := b.label
		switch {
		case v.flying == b.id:
			label = "Sending"
		case a.riskyArm == askSig(r)+b.id:
			label = pressAgain
		}
		key := c.Key(v.sig + promptOf(v) + b.id)
		var el ui.Element
		if b.n != "" {
			el = a.optionButton(key, s, b.n, label)
		} else {
			el = s.WrapPill(key, label, b.kind)
		}
		el.Disabled(off).DimDisabled(v.flying != "" && v.flying != b.id || v.done != "")
		if el.Clicked() && !off {
			a.askPress(r, b, armed)
		}
		return el
	}
	if numbered || !wide {
		ui.Column(c.Key("answers")).Gap(8).Children(func() {
			for _, b := range btns {
				draw(b)
			}
		})
		return
	}
	ui.Row(c.Key("answers")).Gap(10).Wrap().Children(func() {
		for _, b := range slices.Backward(btns) {
			draw(b).Grow(1).Basis(room(b))
		}
	})
}

func pillWidth(label string) float32 { return 40 + 8.2*float32(len([]rune(label))) }

func (a *App) optionButton(c *ui.Context, s *Style, n, label string) ui.Element {
	b := ui.ButtonBase(c).Row().MinHeight(48).Radius(16).Padding(12, 16, 12, 14).Gap(12).AlignItems(ui.Start).Background(s.Fill2).Label(label).Children(func() {
		s.Txt(c, n, s.Type.RowName, s.Text3).Width(14).TextAlign(ui.Center).FontFeatures("tnum").Shrink(0)
		s.Txt(c, label, s.Type.RowName, s.Text).Wrap().TextAlign(ui.Start).Grow(1).Basis(0)
	})
	if b.Pressed() {
		b.Opacity(0.8)
	}
	return b
}
