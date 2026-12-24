package phone

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type rowNow struct {
	Row
	ok bool
}

type asked struct {
	a            *App
	row          func() rowNow
	armed, fresh *ui.Signal[bool]
	worker, here bool
	queue        *AskQueue
}

func (a *App) asked(row func() rowNow) *asked {
	q := &asked{a: a, armed: ui.NewSignal(false), fresh: ui.NewSignal(false)}
	q.row = ui.NewMemoFunc(row, func(x, y rowNow) bool { return reflect.DeepEqual(x, y) }).Get
	n := 0
	a.after(askSettle, func() {
		if n == 0 {
			q.armed.Set(true)
		}
	})
	ui.Watch(func() string {
		a.on()
		if r := q.row(); r.ok {
			v := a.askOf(r.Row)
			return v.sig + "\x00" + itoa(v.turn)
		}
		return ""
	}, func(now, was string) {
		if was == "" || now == "" {
			return
		}
		n++
		mine := n
		if q.armed.Peek() {
			q.fresh.Set(true)
		}
		q.armed.Set(false)
		a.after(askSettle, func() {
			if mine == n {
				q.armed.Set(true)
			}
		})
		a.after(askNote, func() {
			if mine == n {
				q.fresh.Set(false)
			}
		})
	})
	return q
}

func (q *asked) reads() {
	a := q.a
	var stop func()
	var next func()
	quit := func() {
		if stop != nil {
			stop()
			stop = nil
		}
	}
	next = func() {
		quit()
		r := ui.Untrack(q.row)
		if !r.ok || a.away.Peek() {
			return
		}
		a.readItemMail(r.Row)
		a.readAsk(r.Row)
		if asksInPane(r.Item) {
			stop = a.after(promptEvery, next)
		}
	}
	ui.Watch(func() string {
		a.on()
		r := q.row()
		return fmt.Sprint(askSig(r.Row), r.ok, a.connected(r.Machine), a.away.Get())
	}, func(string, string) { next() })
	ui.OnCleanup(quit)
}

func (q *asked) whole(r Row, v *askView) bool {
	if !q.worker || !appui.Answerable(r.Item) {
		return true
	}
	return v.held != nil && v.held.RequestID == r.Item.RequestID && strings.TrimSpace(v.held.Target) != ""
}

type askFace struct {
	id, label, n string
	kind         btnKind
}

type answers struct {
	mark  string
	mode  int
	faces []askFace
	stack bool
}

const (
	answerNone = iota
	answerAllow
	answerPane
	answerButtons
)

func (q *asked) answers(width func() float32) answers {
	a := q.a
	a.on()
	r := q.row()
	if !r.ok || !a.connected(r.Machine) || !waitsForAnswer(r.Item) {
		return answers{}
	}
	v := a.askOf(r.Row)
	btns := a.askButtons(r.Row, v)
	pane := a.needsPane(r.Row, v)
	out := answers{mark: v.mark()}
	switch {
	case !a.mayAnswer(r.Row, v):
		if pane || len(btns) > 0 {
			out.mode = answerAllow
		}
		return out
	case pane:
		out.mode = answerPane
		return out
	case len(btns) == 0:
		return out
	}
	out.mode = answerButtons
	need := float32(-10)
	for _, b := range btns {
		out.faces = append(out.faces, askFace{b.id, b.label, b.n, b.kind})
		need += a.room(r.Row, b.id, b.label) + 10
	}
	out.stack = btns[0].n != "" || need > width()
	return out
}

func (a *App) room(r Row, id, label string) float32 {
	if armsFirst(r, id) {
		return max(a.pill(label), a.pill(pressAgain))
	}
	return a.pill(label)
}

func (a *App) half(longest string) s.Attr {
	return s.Of(s.Grow(1), s.MinWidth(0), s.Basis(func() s.Length { return s.Px(a.pill(longest)) }))
}

func (a *App) pill(label string) float32 { return 44 + 8.6*a.scale()*float32(len([]rune(label))) }

func (q *asked) press(id, mark string) {
	a := q.a
	r := ui.Untrack(q.row)
	if !r.ok || !q.armed.Peek() || !a.connected(r.Machine) {
		return
	}
	v := a.askOf(r.Row)
	if v.mark() != mark || v.flying != "" || v.done != "" || v.cool || !q.whole(r.Row, v) {
		return
	}
	if m := a.machineOf(r.Machine); q.worker && (!m.State.Fresh() || m.State.Err != "") {
		return
	}
	btns := a.askButtons(r.Row, v)
	i := slices.IndexFunc(btns, func(b askButton) bool { return b.id == id })
	if i < 0 {
		return
	}
	if arm := mark + "\x00" + id; armsFirst(r.Row, id) && a.risk != arm {
		a.change(func() { a.risk = arm })
		return
	}
	btns[i].run()
	q.sent(r.Row, v)
}

func (q *asked) sent(r Row, v *askView) {
	if q.queue == nil || v.flying == "" {
		return
	}
	queue := q.queue
	q.a.change(func() { queue.Answered(r) })
	v.failed = func() { queue.Failed(r) }
}

func (q *asked) show(width func() float32) {
	a := q.a
	plan := func() answers { return q.answers(width) }
	ui.DynamicOn(func() string { return fmt.Sprintf("%+v", plan()) }, func(string) {
		p := ui.Untrack(plan)
		r := ui.Untrack(q.row).Row
		switch p.mode {
		case answerAllow:
			button(howToAllow, lookPlain, func() { a.may(r.Machine, a.answerRight(r, a.askOf(r))) })
		case answerPane:
			if q.here {
				button("Answer in the terminal", lookMain, func() { a.change(func() { q.queue.Later(ui.Untrack(q.row).Row) }) })
				return
			}
			button(openPaneToAnswer, lookMain, func() { a.Open(pageOf(routePane, r), a.isWide()) })
		case answerButtons:
			if p.stack {
				column(s.Gap(8)).Children(func() {
					for _, b := range p.faces {
						q.button(b, p.mark)
					}
				})
				return
			}
			row(s.Gap(10)).Children(func() {
				for _, b := range slices.Backward(p.faces) {
					q.button(b, p.mark).Style(s.Grow(1), s.Basis(func() s.Length { return s.Px(a.room(r, b.id, b.label)) }))
				}
			})
		}
	})
}

func (q *asked) button(b askFace, mark string) ui.Element {
	a := q.a
	view := func() *askView {
		a.on()
		return a.askOf(q.row().Row)
	}
	label := func() string {
		switch v := view(); {
		case v.flying == b.id:
			return "Sending"
		case a.risk == mark+"\x00"+b.id:
			return pressAgain
		}
		return b.label
	}
	press := func() { q.press(b.id, mark) }
	var el ui.Element
	if b.n != "" {
		el = option(b.n, label, press)
	} else {
		el = button(label, b.kind.look(), press)
	}
	return el.Disabled(func() bool {
		v := view()
		return v.flying != "" && v.flying != b.id || v.done != ""
	})
}

func option(n string, label func() string, fn func()) ui.Element {
	return tap(label, fn).Style(s.Direction(s.Horizontal), s.MinHeight(48), s.Radius(16), s.Padding(12, 16, 12, 14), s.Gap(12), s.Align(s.Start), s.Background(tone.Fill)).Children(func() {
		txt(n, font.Button, tone.Text3).Style(s.MinWidth(14), s.TextAlign(s.Center), s.NoShrink(true), s.FontFeatures("cv11, ss01, tnum"))
		txt(label, font.Button, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
	})
}

func (q *asked) says() {
	a := q.a
	state := func() (string, s.Color) {
		a.on()
		r := q.row()
		m := a.machineOf(r.Machine)
		if m == nil || !m.Up() {
			return r.Machine + " is not connected. You can answer when it connects again.", tone.Text2
		}
		if !r.ok {
			return "", tone.Text2
		}
		switch v := a.askOf(r.Row); {
		case v.stuck != "":
			return v.stuck, tone.Need
		case v.err != "":
			return v.err, tone.Need
		case v.readErr != "":
			return v.readErr, tone.Need
		case q.fresh.Get():
			return "This is a new request.", tone.Need
		case !a.mayAnswer(r.Row, v):
			return deniedTitle(r.Machine, []string{a.answerRight(r.Row, v)}), tone.Text2
		case v.held != nil && !q.whole(r.Row, v):
			return "The command is unavailable. Check the terminal.", tone.Need
		}
		return "", tone.Text2
	}
	words := func() string { w, _ := state(); return w }
	ui.Show(func() bool { return words() != "" }, func() {
		txt(words, font.Small, tone.Text2).Role(ui.RoleStatus).Style(s.TextColor(func() s.Color { _, c := state(); return c }))
	})
}

type askSeen struct {
	row     Row
	loaded  bool
	reading bool
	prompt  *dc.Prompt
	held    *dc.Approval
	mail    itemMail
}

func (q *asked) detail() {
	a := q.a
	seen := ui.NewMemoFunc(func() *askSeen {
		a.on()
		r := q.row()
		v := a.askOf(r.Row)
		return &askSeen{row: r.Row, loaded: v.loaded, reading: v.busy && !v.loaded, prompt: v.prompt, held: v.held, mail: v.mail}
	}, func(x, y *askSeen) bool { return reflect.DeepEqual(x, y) })
	ui.DynamicOn(seen.Get, func(d *askSeen) { q.text(d) })
}

func (q *asked) text(d *askSeen) {
	a, r, it := q.a, d.row, d.row.Item
	a.itemBody(r, d.mail)
	if it == nil {
		return
	}
	_, cmd := Decision(it)
	switch {
	case isPlan(it):
		if d.held != nil {
			ui.DynamicOn(a.scale, func(float32) { a.prose(d.held.Plan) })
		}
	case isHeldEdit(it):
		if d.held != nil && d.held.Edit != nil {
			change(d.held.Edit)
		} else {
			code(cmd)
		}
	case it.Kind == dc.AttentionApproval && heldItem(it):
		if d.held != nil && (len(d.held.Target) > len(cmd) || q.worker) {
			cmd = d.held.Target
		}
		code(cmd)
	case asksInPane(it) && d.prompt != nil && d.prompt.Found:
		text := promptText(d.prompt, it.Kind == dc.AttentionQuestion)
		if text == "" && it.Kind == dc.AttentionApproval {
			text = cmd
		}
		if strings.TrimSpace(text) != strings.TrimSpace(askTitle(r, &askView{prompt: d.prompt})) {
			code(text)
		}
	case it.Kind == dc.AttentionApproval:
		code(cmd)
	}
	if place := placeLine(r); place != "" && !isHeldEdit(it) {
		txt(place, font.Line, tone.Text2)
	}
	if len(it.AlwaysScope) > 0 && !risky(it) && slices.Contains(it.Options, dc.DecideAlways) && appui.Answerable(it) {
		for _, w := range alwaysLines(it.AlwaysScope) {
			txt(w, font.Small, tone.Text2)
		}
	}
	if risky(it) {
		txt("This action matches a risk rule: "+strings.Join(it.Risk, ", ")+".", font.Small, tone.Err)
		if d.held != nil {
			for _, h := range d.held.Risk {
				if h.Why != "" {
					txt(h.Rule+": "+h.Why, font.Small, tone.Text2)
				}
			}
		}
	}
	if d.reading {
		slow := ui.NewSignal(false)
		a.after(askSlow, func() { slow.Set(true) })
		ui.Show(slow.Get, func() {
			row(s.Gap(10)).Children(func() {
				ui.Spinner().Style(s.Size(s.Px(14)))
				txt("Reading the request", font.Small, tone.Text2)
			})
		})
	}
}

func well(content func()) {
	column(s.Padding(14, 16), s.Radius(16), s.Background(tone.Well)).Children(content)
}

func code(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	well(func() { mono(strings.ReplaceAll(text, "\t", "    "), font.Command, tone.Text).Selectable() })
}

func change(e *dc.HeldEdit) {
	side := func(op, text string, bg s.Color) {
		if text == "" {
			return
		}
		ui.Row().Style(s.Padding(8, 12, 8, 10), s.Gap(8), s.Align(s.Start), s.Background(bg)).Children(func() {
			mono(op, font.Command, tone.Text2).Style(s.Width(10), s.NoShrink(true))
			mono(strings.TrimSuffix(strings.ReplaceAll(text, "\t", "    "), "\n"), font.Command, tone.Text).Selectable().Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
		})
	}
	column(s.Radius(16), s.Background(tone.Well), s.Overflow(s.Clip)).Children(func() {
		mono(e.Path, font.Command, tone.Text).Style(s.Padding(12, 14, 10, 14))
		for i, h := range e.Hunks {
			if i > 0 {
				ui.Box().Style(s.Height(10))
			}
			side("-", h.Old, tone.Err.Alpha(0.13))
			side("+", h.New, tone.Ok.Alpha(0.13))
			if h.ReplaceAll {
				txt("This change replaces every match in the file.", font.Small, tone.Text2).Style(s.Padding(8, 14))
			}
		}
	})
	if e.Tool == "Write" {
		txt("This writes the whole file.", font.Small, tone.Text2)
	}
}

func (a *App) age(at func() int64) ui.Element {
	return txt(func() string {
		a.clock.Get()
		return Age(a.now(), at(), false)
	}, font.Line, tone.Text3).Style(s.FontFeatures("cv11, ss01, tnum"), s.NoWrap(true))
}

type replyKind int

const (
	replyNone replyKind = iota
	replyReason
	replyAnswer
	replyMessage
	replyLacks
)

func (q *asked) replyKind() replyKind {
	a := q.a
	a.on()
	r := q.row()
	it := r.Item
	if !r.ok {
		return replyNone
	}
	v := a.askOf(r.Row)
	reason := heldItem(it) && !isAsk(it) && (it.Kind == dc.AttentionApproval || it.Kind == dc.AttentionPlan)
	ans := a.textAnswer(r.Row, v)
	switch {
	case r.Window() == "" && !reason || appui.AnsweredThere(it) || it != nil && (it.Host != "" || it.Kind == dc.AttentionResume):
		return replyNone
	case reason || ans:
		if len(a.grantOf(r.Machine, "respond").Missing) > 0 {
			return replyNone
		}
		if reason {
			return replyReason
		}
		return replyAnswer
	case len(a.grantOf(r.Machine, messageRight(r.Harness())).Missing) > 0:
		return replyLacks
	}
	return replyMessage
}

func (q *asked) reply(leave func()) {
	a := q.a
	ui.DynamicOn(q.replyKind, func(kind replyKind) {
		if kind == replyNone {
			return
		}
		r := ui.Untrack(q.row).Row
		if kind == replyLacks {
			a.lacks(r.Machine, messageRight(r.Harness()))
			return
		}
		hint, small := "Message "+r.Name(), "Message"
		switch {
		case kind == replyReason && isPlan(r.Item):
			hint, small = "Keep planning and say why", "Say why"
		case kind == replyReason:
			hint, small = "Reject and say why", "Say why"
		case kind == replyAnswer:
			hint, small = "Answer "+r.Name(), "Answer"
		}
		shown := func() string {
			if a.scale() >= largeText || len([]rune(hint)) > 28 {
				return small
			}
			return hint
		}
		d := a.draft(replyDraft(r))
		ui.Watch(d.Get, func(now, was string) {
			if now != was {
				a.keepDrafts()
			}
		})
		can := func() bool {
			a.on()
			now := q.row()
			v := a.askOf(now.Row)
			return v.flying == "" && v.done == "" && (kind == replyMessage || a.connected(now.Machine))
		}
		sendBox(d, hint, shown, can, func(on bool) {
			if on {
				a.replying.Set(true)
			}
		}, func() { q.send(kind, d, leave) })
	})
}

func (q *asked) send(kind replyKind, d *ui.Signal[string], leave func()) {
	a := q.a
	r := ui.Untrack(q.row)
	text := strings.TrimSpace(d.Peek())
	if !r.ok || text == "" {
		return
	}
	v := a.askOf(r.Row)
	switch kind {
	case replyReason:
		if a.decide(r.Row, v, "reason", dc.ApprovalReply{Decision: dc.DecideDeny, Message: text}, "Rejected the request from "+r.Name(), d) {
			q.sent(r.Row, v)
		}
	case replyAnswer:
		if !q.armed.Peek() || !a.textAnswer(r.Row, v) {
			return
		}
		if a.press(r.Row, v, answerText, dc.PromptAnswer{Action: answerText, Value: text, PromptID: v.prompt.PromptID}, "Answered "+r.Name(), d) {
			q.sent(r.Row, v)
		}
	default:
		if _, err := a.send(pageOf(routeTalk, r.Row), message{Text: text}); err != nil {
			a.say(err.Error(), nil)
			return
		}
		d.Set("")
		leave()
	}
}

func sendBox(d *ui.Signal[string], hint string, shown func() string, can func() bool, focus func(bool), send func()) {
	ready := func() bool { return can() && strings.TrimSpace(d.Get()) != "" }
	submit := func() {
		if ui.Untrack(ready) {
			send()
		}
	}
	ui.Row().Style(s.MinHeight(52), s.NoShrink(true), s.Radius(26), s.Background(tone.Fill), s.Padding(2, 2, 2, 20), s.Gap(4), s.Align(s.End)).Children(func() {
		in := ui.TextAreaBase(d).Placeholder(shown).Lines(1, 6).Autocorrect(true).ReturnKey(ui.ReturnSend).OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEnter || k.Mods != 0 {
				return false
			}
			submit()
			return true
		})
		in.OnFocus(focus)
		in.Label(hint).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingY(12), face(font.Body), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
		tap("Send", submit).Disabled(func() bool { return !ready() }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
			if ready() {
				return tone.PrimBg
			}
			return tone.Fill2
		}), s.Disabled(s.Opacity(1))).DimDisabled(false).Children(func() {
			ui.Icon(icon("arrow-up")).Style(s.Size(s.Px(20)), s.TextColor(func() s.Color {
				if ready() {
					return tone.PrimFg
				}
				return tone.Text3
			}))
		})
	})
}

func (q *asked) title() string {
	q.a.on()
	r := q.row()
	return askTitle(r.Row, q.a.askOf(r.Row))
}

func (a *App) noteAt(r Row) string {
	if r.Item != nil && r.Item.SnoozedUntil != 0 {
		return snoozedWords(a.now(), r.Item.SnoozedUntil) + "."
	}
	return a.Ended(r)
}

func placeOf(r Row) string { return cmp.Or(onWord(r.Session(), r.Machine), r.Machine) }
