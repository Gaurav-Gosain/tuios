package phone

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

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
	page, small  bool
	near         bool
	all          *ui.Signal[bool]
	holds        int
	queue        *AskQueue
	read         *askRead
	sizes        *askSizes
	pane         bool
	writes       *ui.Signal[bool]
	toWrite      bool
	arm          string
}

func (q *asked) up(r Row) bool {
	if !q.a.connected(r.Machine) {
		return false
	}
	if !q.pane {
		return true
	}
	open := q.a.openOf(pageOf(routePane, r))
	return open == nil || open.state.Get().err != Offline
}

func (q *asked) hold() int {
	q.holds++
	mine := q.holds
	q.armed.Set(false)
	q.a.after(askSettle, func() {
		if mine == q.holds {
			q.armed.Set(true)
			q.glance()
		}
	})
	return mine
}

func (a *App) asked(row func() rowNow) *asked {
	q := &asked{a: a, armed: ui.NewSignal(false), fresh: ui.NewSignal(false), all: ui.NewSignal(false), read: newAskRead(), writes: ui.NewSignal(false)}
	ui.OnCleanup(func() {
		if q.arm != "" {
			a.soon(func() { a.unarm(q.arm) })
		}
	})
	q.follows()
	q.row = ui.NewMemoFunc(row, func(x, y rowNow) bool { return reflect.DeepEqual(x, y) }).Get
	a.after(askSettle, func() {
		if q.holds == 0 {
			q.armed.Set(true)
			q.glance()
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
		if q.armed.Peek() {
			q.fresh.Set(true)
		}
		mine := q.hold()
		a.after(askNote, func() {
			if mine == q.holds {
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
		return fmt.Sprint(askSig(r.Row), r.ok, a.connected(r.Machine), a.linkNo(r.Machine), a.away.Get())
	}, func(string, string) { next() })
	ui.OnCleanup(quit)
}

func (q *asked) whole(r Row, v *askView) bool {
	if !appui.Answerable(r.Item) {
		return true
	}
	if !q.worker {
		return v.held != nil || !cutLine(r.Item.Summary)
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
	part  bool
	more  bool
	scope string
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
	if !r.ok || !q.up(r.Row) || !waitsForAnswer(r.Item) {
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
	out.mode, out.part = answerButtons, q.partly(r.Row)
	need := func() float32 {
		w := float32(-10)
		for _, b := range out.faces {
			w += a.room(r.Row, b.id, b.label) + 10
		}
		if out.more {
			w += touch + 14
		}
		return w
	}
	for _, b := range btns {
		out.faces = append(out.faces, askFace{b.id, b.label, b.n, b.kind})
	}
	always := func(b askFace) bool { return b.id == "always" }
	if q.small && !q.all.Get() && need() > width() && slices.ContainsFunc(out.faces, always) {
		out.faces, out.more = slices.DeleteFunc(out.faces, always), true
	}
	out.stack = btns[0].n != "" || need() > width()
	if slices.ContainsFunc(out.faces, always) {
		if isPlan(r.Item) {
			out.scope = "If you accept edits, the agent can edit files without asking again in this session."
		} else {
			out.scope = strings.Join(alwaysLines(r.Item.AlwaysScope), "\n")
		}
	}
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
	if !r.ok || !q.armed.Peek() || !ui.Untrack(func() bool { return q.up(r.Row) }) {
		return
	}
	v := a.askOf(r.Row)
	if v.mark() != mark || v.flying != "" || v.done != "" || v.cool || !q.whole(r.Row, v) {
		return
	}
	if allows(r.Row, id) && q.read.sees.Peek() != sightWhole {
		q.read.more()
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
		q.arm = arm
		a.change(func() { a.risk = arm })
		a.after(againFor, func() { a.unarm(arm) })
		return
	}
	btns[i].run()
	q.sent(r.Row, v)
}

const againFor = 30 * time.Second

func (a *App) unarm(arm string) {
	if arm != "" && a.risk == arm {
		a.change(func() { a.risk = "" })
	}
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
			q.faces(p, r, width)
		}
	})
}

func (q *asked) faces(p answers, r Row, width func() float32) {
	a := q.a
	if p.faces[0].n != "" {
		n := 1
		for n < len(p.faces) && p.faces[n].n != "" {
			n++
		}
		column(s.Gap(1)).Children(func() {
			for _, b := range p.faces[:n] {
				q.button(b, p, r)
			}
		})
		for _, b := range p.faces[n:] {
			q.button(b, p, r)
		}
		return
	}
	side := func(faces []askFace) {
		row(s.Gap(8), s.Wrap(p.stack), s.Align(s.Stretch)).Children(func() {
			if p.more {
				tap("More answers", func() {
					q.hold()
					q.all.Set(true)
				}).Style(s.Size(s.Px(52)), s.Radius(controlRadius), s.Background(tone.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon("ellipsis", 21, tone.Text2) })
			}
			for _, b := range slices.Backward(faces) {
				q.button(b, p, r).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Basis(func() s.Length { return s.Px(min(a.room(r, b.id, b.label), max(width(), touch))) }))
			}
		})
	}
	if i := slices.IndexFunc(p.faces, func(b askFace) bool { return b.id == "always" }); i >= 0 && p.scope != "" {
		side(slices.Concat(p.faces[:i], p.faces[i+1:]))
		column(s.Gap(8)).Children(func() {
			q.button(p.faces[i], p, r)
			txt(p.scope, font.Small, tone.Text2).Style(s.TextAlign(s.Start))
		})
		return
	}
	if !p.stack {
		side(p.faces)
		return
	}
	column(s.Gap(8)).Children(func() {
		q.button(p.faces[0], p, r)
		if len(p.faces) > 1 || p.more {
			side(p.faces[1:])
		}
	})
}

func (q *asked) button(b askFace, p answers, r Row) ui.Element {
	a, mark := q.a, p.mark
	gated := allows(r, b.id)
	part := gated && p.part
	view := func() *askView {
		a.on()
		return a.askOf(q.row().Row)
	}
	label := func() string {
		switch v := view(); {
		case v.flying == b.id:
			return "Sending"
		case part && b.n == "" && b.id != "always":
			return readMore
		case a.risk == mark+"\x00"+b.id:
			return pressAgain
		}
		return b.label
	}
	press := func() { q.press(b.id, mark) }
	var el ui.Element
	if b.n != "" {
		el = numberedAnswer(b.n, label, press, true)
	} else {
		k := b.kind.look()
		if part && !isPlan(r.Item) {
			k = lookPlain
		}
		el = button(label, k, press)
		if k == lookMain && isPlan(r.Item) {
			q.planDelay(el)
		}
	}
	if part && (b.n != "" || b.id == "always" && !isPlan(r.Item)) {
		el.Style(s.Background(tone.Well), s.TextColor(tone.Text2))
	}
	if gated && (b.id != "always" || !q.read.allow.Valid()) {
		q.read.allow = el
	}
	return el.Disabled(func() bool {
		v := view()
		return !q.armed.Get() || v.flying != "" && v.flying != b.id || v.done != ""
	})
}

func (q *asked) planDelay(el ui.Element) {
	progress := ui.NewAnimated(0, ui.Animation{Duration: askSettle})
	ui.Watch(q.armed.Get, func(ready, _ bool) {
		progress.Jump(0)
		if !ready {
			progress.Set(1)
		}
	})
	ui.Watch(progress.Get, func(part, _ float32) {
		el.DrawOver(func(p *ui.Painter, box ui.Rect) {
			if part > 0 {
				p.Fill(ui.Rect{X: box.X + 16, Y: box.Y + box.H - 6, W: (box.W - 32) * part, H: 3}, tone.PrimFg, 1.5)
			}
		})
	})
}

func option(n string, label func() string, fn func()) ui.Element {
	return numberedAnswer(n, label, fn, false)
}

func numberedAnswer(n string, label func() string, fn func(), grouped bool) ui.Element {
	el := tap(label, fn).Style(s.Direction(s.Horizontal), s.MinHeight(52), s.Padding(12), s.Gap(12), s.Align(s.Start))
	fg, bg := tone.Accent, tone.Accent.Alpha(0.12)
	if grouped {
		el.Style(s.Position(s.Relative), s.Radius(14))
	} else {
		el.Style(s.Gap(8), s.Radius(16), s.Background(tone.Fill))
		fg, bg = tone.Text2, tone.Fill
	}
	return el.Children(func() {
		if grouped {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(3.5), s.Bottom(3.5), s.Radius(14), s.Background(tone.Accent.Alpha(0.09)))
		}
		row(s.MinWidth(24), s.MinHeight(24), s.MarginTop(1), s.NoShrink(true), s.Justify(s.Center), s.Radius(8), s.Background(bg)).Children(func() {
			txt(n, font.Section, fg).Style(tabular)
		})
		txt(label, font.Body, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontWeight(500), s.TextAlign(s.Start))
	})
}

func (q *asked) says() {
	a := q.a
	state := func() (string, s.Color) {
		a.on()
		r := q.row()
		if !r.ok {
			return "", tone.Text2
		}
		switch v := a.askOf(r.Row); {
		case v.stuck != "":
			return v.stuck, tone.Need
		case v.err != "":
			return v.err, tone.Need
		case !q.up(r.Row):
			return r.Machine + " is not connected. You can answer when it connects again.", tone.Text2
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

func (q *asked) detail(gap float32) {
	a := q.a
	seen := ui.NewMemoFunc(func() *askSeen {
		a.on()
		r := q.row()
		v := a.askOf(r.Row)
		return &askSeen{row: r.Row, loaded: v.loaded, reading: v.busy && !v.loaded, prompt: v.prompt, held: v.held, mail: v.mail}
	}, func(x, y *askSeen) bool { return reflect.DeepEqual(x, y) })
	ui.DynamicOn(seen.Get, func(d *askSeen) {
		el := column(s.Gap(gap))
		el.Children(func() { q.text(d) })
		q.read.must(el)
	})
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
		codeOf(it, cmd)
	case asksInPane(it) && d.prompt != nil && d.prompt.Found:
		text := promptText(d.prompt, it.Kind == dc.AttentionQuestion)
		if text == "" && it.Kind == dc.AttentionApproval {
			text = cmd
		}
		switch {
		case strings.TrimSpace(text) == strings.TrimSpace(askTitle(r, &askView{prompt: d.prompt})):
		case text == cmd:
			codeOf(it, cmd)
		default:
			code(text)
		}
	case it.Kind == dc.AttentionApproval:
		codeOf(it, cmd)
	}
	if place := placeLine(r); place != "" && !isHeldEdit(it) && place != "In "+placeOf(r)+"." {
		txt(place, font.Line, tone.Text2)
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

func riskBox(lines []string) ui.Element {
	return column(s.Padding(12, 16), s.Gap(8), s.Radius(16), s.Background(tone.Err.Alpha(0.09))).Children(func() {
		for i, words := range lines {
			row(s.Gap(10), s.Align(s.Start)).Children(func() {
				ui.Box().Style(s.Size(s.Px(20)), s.NoShrink(true), s.MarginTop(1)).Children(func() {
					if i == 0 {
						Icon("circle-alert", 20, tone.Err)
					}
				})
				txt(words, font.Line, tone.Err).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			})
		}
	})
}

func (q *asked) risks() {
	lines := func() string {
		q.a.on()
		r := q.row()
		if r.Item == nil {
			return ""
		}
		return strings.Join(riskWords(r.Item, q.a.askOf(r.Row)), "\n")
	}
	ui.DynamicOn(lines, func(text string) {
		if text != "" {
			q.read.must(riskBox(strings.Split(text, "\n")))
		}
	})
}

func well(content func()) {
	column(s.Padding(16), s.Radius(16), s.Background(tone.Well)).Children(content)
}

func code(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	well(func() { mono(strings.ReplaceAll(text, "\t", "    "), font.Command, tone.Text).Selectable() })
}

func codeOf(it *dc.AttentionItem, text string) {
	if !runs(it) || strings.TrimSpace(text) == "" {
		code(text)
		return
	}
	well(func() { coded(commandText(text), font.Command).Selectable() })
}

func change(e *dc.HeldEdit) {
	side := func(op, text string, bg s.Color) {
		if text == "" {
			return
		}
		ui.Row().Style(s.Padding(12), s.Gap(8), s.Align(s.Start), s.Background(bg)).Children(func() {
			mono(op, font.Command, tone.Text).Style(s.NoShrink(true))
			mono(strings.TrimSuffix(strings.ReplaceAll(text, "\t", "    "), "\n"), font.Command, tone.Text).Selectable().Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
		})
	}
	column(s.Radius(16), s.Background(tone.Well), s.Overflow(s.Clip)).Children(func() {
		mono(e.Path, font.Command, tone.Text).Style(s.Padding(12, 16))
		for i, h := range e.Hunks {
			if i > 0 {
				ui.Box().Style(s.Height(10))
			}
			side("-", h.Old, tone.Err.Alpha(0.13))
			side("+", h.New, tone.Ok.Alpha(0.13))
			if h.ReplaceAll {
				txt("This change replaces every match in the file.", font.Small, tone.Text2).Style(s.Padding(8, 16))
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

type replyTo struct {
	kind  replyKind
	draft string
}

func (q *asked) replyTo() replyTo {
	kind := q.replyKind()
	r := q.row().Row
	if kind == replyReason || kind == replyAnswer {
		return replyTo{kind, boundDraft(r, q.a.askOf(r))}
	}
	return replyTo{kind, replyDraft(r)}
}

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
	ui.DynamicOn(q.replyTo, func(to replyTo) {
		kind := to.kind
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
			hint, small = "Keep planning and say why", "Why not?"
		case kind == replyReason:
			hint, small = "Reject and say why", "Why reject?"
		case kind == replyAnswer:
			hint, small = "Answer "+r.Name(), "Answer"
		}
		if q.page && isChoice(r.Item) {
			small = "Other answer"
		}
		voice := ui.NewSignal(voiceOff)
		width := ui.NewSignal(float32(0))
		size := textSize(font.Body)
		need := ui.NewMemo(func() float32 {
			return ui.ShapeText(hint, s.Of(s.Font(UIFont), s.FontSize(size())), 0).Width
		})
		shown := func() string {
			switch {
			case voice.Get() == voiceOn:
				return "Listening"
			case voice.Get() == voiceNone:
				return "No speech recorded. Type instead."
			case width.Get() < 6*size() && kind == replyReason:
				return "Why?"
			case width.Get() < 7*size() && isChoice(r.Item):
				return "Answer"
			case q.page && isChoice(r.Item), width.Get() < need.Get()+2:
				return small
			}
			return hint
		}
		d := a.draft(to.draft)
		for _, old := range a.leftWords(r, to.draft) {
			a.offerWords(old, d)
		}
		ui.Watch(d.Get, func(now, was string) {
			if now != was {
				a.keepDrafts()
			}
		})
		can := func() bool {
			a.on()
			now := q.row()
			v := a.askOf(now.Row)
			return v.flying == "" && v.done == "" && (kind == replyMessage || q.armed.Get() && q.up(now.Row))
		}
		var speak func()
		if a.Hooks.Dictate != nil {
			speak = func() { a.speakIn(d, voice) }
			a.voiceAsk(d, voice)
		}
		face := raisedStyle
		if q.small {
			face = s.Background(tone.Fill)
		}
		useful := func() bool {
			a.on()
			return kind == replyMessage || q.up(q.row().Row) || q.writes.Get() || strings.TrimSpace(d.Get()) != ""
		}
		ui.Show(useful, func() {
			in := sendBox(d, hint, face, shown, can, func() bool { return voice.Get() == voiceOn }, speak, func(on bool) {
				q.writes.Set(on)
				if on {
					a.replying.Set(true)
				}
			}, func() { q.send(to, d, leave) })
			box := in.Size()
			ui.Watch(func() float32 { return box.Get().Width }, func(w, _ float32) { width.Set(w) })
			if kind == replyAnswer {
				v := a.askOf(r)
				ui.Watch(func() bool { a.on(); return a.focusAsk == v }, func(write, _ bool) {
					if write {
						a.focusAsk = nil
						if v.prompt != nil && len(v.prompt.Options) == 0 && !a.away.Peek() {
							in.Focus()
						}
					}
				})
			}
			if q.toWrite {
				q.toWrite = false
				in.Focus()
			}
		})
		ui.OnCleanup(func() { q.writes.Set(false) })
	})
}

func (a *App) offerWords(old, d *ui.Signal[string]) {
	ui.Show(func() bool { return strings.TrimSpace(old.Get()) != "" }, func() {
		column(s.Gap(8)).Children(func() {
			txt("You wrote this before the request changed.", font.Small, tone.Text2)
			txt(old, font.Body, tone.Text).Selectable().Style(s.MaxLines(4))
			row(s.Gap(8), s.Wrap(true), s.Justify(s.End)).Children(func() {
				button("Delete", lookQuiet, func() {
					old.Set("")
					a.keepDrafts()
				}).Label("Delete these words")
				button("Use it here", lookPlain, func() {
					d.Set(joinWords(old.Peek(), d.Peek()))
					old.Set("")
					a.keepDrafts()
				})
			})
		})
	})
}

func (q *asked) send(to replyTo, d *ui.Signal[string], leave func()) {
	a, kind := q.a, to.kind
	r := ui.Untrack(q.row)
	text := strings.TrimSpace(d.Peek())
	if !r.ok || text == "" || ui.Untrack(q.replyTo) != to || kind != replyMessage && !q.armed.Peek() {
		return
	}
	v := a.askOf(r.Row)
	switch kind {
	case replyReason:
		if a.decide(r.Row, v, "reason", dc.ApprovalReply{Decision: dc.DecideDeny, Message: text}, "Rejected the request from "+r.Name(), d) {
			q.sent(r.Row, v)
		}
	case replyAnswer:
		if !a.textAnswer(r.Row, v) {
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
		a.flushDrafts(draftRetry)
		leave()
	}
}

type voiceState int

const (
	voiceOff voiceState = iota
	voiceAsks
	voiceOn
	voiceNone
)

func (a *App) voiceAsk(d *ui.Signal[string], voice *ui.Signal[voiceState]) {
	ui.Show(func() bool { return voice.Get() == voiceAsks }, func() {
		column(s.Gap(8)).Children(func() {
			txt("The speech service of this device can send your voice to its maker.", font.Small, tone.Text2)
			row(s.Gap(8), s.Justify(s.End)).Children(func() {
				button("Cancel", lookQuiet, func() { voice.Set(voiceOff) })
				button("Speak", lookPlain, func() {
					a.form.kept.Voice = true
					a.keepForm()
					a.speakIn(d, voice)
				})
			})
		})
	})
}

func (a *App) speakIn(d *ui.Signal[string], voice *ui.Signal[voiceState]) {
	if voice.Peek() == voiceOn {
		return
	}
	if a.Hooks.Speech != nil && !a.Settings().VoicePack {
		a.voiceOptions(func() { a.voiceField(d, voice) })
		return
	}
	if a.Hooks.Speech == nil && !a.form.kept.Voice {
		voice.Set(voiceAsks)
		return
	}
	a.voiceField(d, voice)
}

func (a *App) voiceField(d *ui.Signal[string], voice *ui.Signal[voiceState]) {
	voice.Set(voiceOn)
	a.dictateField(func(words string) {
		words = strings.TrimSpace(words)
		if words == "" {
			voice.Set(voiceNone)
			return
		}
		voice.Set(voiceOff)
		text := d.Peek()
		if text != "" && !strings.HasSuffix(text, " ") && !strings.HasSuffix(text, "\n") {
			text += " "
		}
		d.Set(text + words)
		a.keepDrafts()
	})
}

func sendBox(d *ui.Signal[string], hint string, look s.Attr, shown func() string, can, hears func() bool, speak func(), focus func(bool), send func()) (in *ui.TextAreaElement) {
	ready := func() bool { return can() && !hears() && strings.TrimSpace(d.Get()) != "" }
	submit := func() {
		if ui.Untrack(ready) {
			send()
		}
	}
	size := textSize(font.Body)
	side := func() s.Length { return s.Px(max(48, size()*font.Body.Line/font.Body.Size+24)) }
	square := s.Of(s.Width(side), s.Height(side))
	box := ui.Row()
	overKeys(box)
	box.Style(s.MinHeight(56), s.NoShrink(true), s.Radius(controlRadius+4), look, s.Padding(4, 4, 4, 18), s.Gap(4), s.Align(s.End)).Children(func() {
		in = ui.TextAreaBase(d).Placeholder(shown).Lines(1, 6).Autocorrect(true).ReturnKey(ui.ReturnSend).OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEnter || k.Mods != 0 {
				return false
			}
			submit()
			return true
		})
		in.OnFocus(focus)
		in.Label(hint).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingY(12), face(font.Body), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
		if speak != nil {
			iconButton("mic", "Speak", speak).Disabled(hears).Style(square)
		}
		tap("Send", submit).Disabled(func() bool { return !ready() }).Style(square, s.Radius(controlRadius), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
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
	return in
}

func isChoice(it *dc.AttentionItem) bool {
	return it != nil && (it.Kind == dc.AttentionQuestion || it.Kind == dc.AttentionAsk)
}

func (q *asked) long() bool {
	q.a.on()
	r := q.row()
	it := r.Item
	switch {
	case it == nil:
		return false
	case isPlan(it), isHeldEdit(it), it.Kind == dc.AttentionMail:
		return true
	}
	v := q.a.askOf(r.Row)
	t := itemText(r.Row)
	_, cmd := Decision(it)
	if v.held != nil && len(v.held.Target) > len(cmd) {
		cmd = v.held.Target
	}
	parts := append([]string{q.title(), cmd, t.Body, t.Quote}, append(slices.Clone(t.Points), t.Warnings...)...)
	if v.prompt != nil && v.prompt.Found {
		parts = append(parts, promptText(v.prompt, it.Kind == dc.AttentionQuestion))
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	return len([]rune(text)) > longRunes || strings.Count(text, "\n") > longLines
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
	if r.Agent != nil && r.Agent.QuietSince != 0 && r.Item == nil {
		if w := a.quietNote(r); w != "" {
			return w + "."
		}
	}
	return a.Ended(r)
}

const quietLeast = 2 * time.Minute

func (a *App) quietNote(r Row) string {
	if w := a.helping(r); w != "" {
		return w
	}
	a.clock.Get()
	return silence(a.now(), r.Agent.QuietSince)
}

func (a *App) helping(r Row) string {
	n := runningHelpers(r.Agent)
	for _, h := range a.helpers(pageOf(routeTalk, r)) {
		if h.State == dc.AgentWorking {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return plural(n, "helper works", "helpers work")
}

func silence(now time.Time, since int64) string {
	switch d := now.Sub(time.Unix(0, since)); {
	case d < quietLeast:
		return ""
	case d < time.Hour:
		return "No news for " + itoa(int(d.Minutes())) + " min"
	default:
		return "No news for " + itoa(int(d.Hours())) + " h"
	}
}

func placeOf(r Row) string { return cmp.Or(onWord(r.Session(), r.Machine), r.Machine) }
