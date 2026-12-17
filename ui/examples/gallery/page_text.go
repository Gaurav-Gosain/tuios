package main

import (
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "input", Order: 30, New: newInputDemo})
	register(Page{Name: "textarea", Order: 31, New: newTextareaDemo})
}

func field(f *ui.Frame, x, y, w int, label string, in *kit.Input, st token.State) int {
	f.Text(x, y, label, f.Style(ui.TextMuted, 0), w)
	in.Draw(f, cell.Rect{X: x, Y: y + 2, W: w, H: 1}, st)
	return y + 3 + in.Height()
}

type inputDemo struct {
	states  [8]kit.Input
	live    kit.Input
	focused bool
	said    string
}

func minThree(s string) string {
	if len([]rune(strings.TrimSpace(s))) < 3 {
		return "Type three letters or more."
	}
	return ""
}

func newInputDemo() Demo {
	d := &inputDemo{focused: true}
	s := &d.states
	s[0] = kit.Input{Icon: '\uf002', Placeholder: "Search sessions"}
	s[1] = kit.Input{Icon: '›'}
	s[1].SetValue("fix-focus-ring")
	s[1].SetCaret(4)
	s[2] = kit.Input{Icon: '›'}
	s[2].SetValue("deploy the staging build")
	s[2].Select(11, 18)
	s[3] = kit.Input{Icon: '\uf0e0', Validate: func(v string) string {
		if !strings.Contains(v, "@") {
			return "Type an address with an @."
		}
		return ""
	}}
	s[3].SetValue("tilly.example")
	s[3].Update(ui.Key("enter"))
	s[4] = kit.Input{Icon: '\uf023', Mask: '•'}
	s[4].Secret = true
	s[4].SetValue("hunter22")
	s[5] = kit.Input{Icon: '›'}
	s[5].SetValue("café, naïve and e\u0301 move as one")
	s[6] = kit.Input{Icon: '\uf07b', Disabled: true}
	s[6].SetValue("~/dev/tuios")
	s[7] = kit.Input{Icon: '›'}
	s[7].SetValue("a long branch name that does not fit in the field")
	s[7].SetCaret(20)

	h := &behavior.History{}
	for _, v := range []string{"build", "review-queue", "fix-flaky-attach"} {
		h.AddText(v)
	}
	d.live = kit.Input{ID: hit.Key("gallery.input.live"), Icon: '›', Placeholder: "Name the session", History: h, Validate: minThree}
	d.live.SetValue("agents")
	return d
}

func (d *inputDemo) Update(ev ui.Event) ui.Action {
	if ev.Kind == ui.MouseEvent {
		a := d.live.Update(ev)
		if ev.Mouse.Action == ui.Press {
			d.focused = a.Used()
		}
		return a
	}
	if !d.focused {
		return ui.Action{}
	}
	a := d.live.Update(ev)
	switch a.Kind {
	case ui.Activate:
		d.said = "Saved " + a.Text + "."
		d.live.Reset()
	case ui.Dismiss:
		d.focused = false
	case ui.Copy, ui.Cut:
		d.said = "Copied " + a.Text + "."
	}
	return a
}

func (d *inputDemo) Draw(f *ui.Frame, r cell.Rect) {
	colW := (r.W - 12) / 3
	ax, bx, cx := r.X+3, r.X+3+colW+3, r.X+3+2*(colW+3)
	y := r.Y + 1
	s := &d.states
	y = field(f, ax, y, colW, "Rest, with a placeholder", &s[0], 0)
	y = field(f, ax, y, colW, "Focused, the caret on a letter", &s[1], token.Focused)
	y = field(f, ax, y, colW, "A selection", &s[2], token.Focused)
	_ = field(f, ax, y, colW, "Invalid, with its message", &s[3], token.Focused)
	y = r.Y + 1
	y = field(f, bx, y, colW, "A secret", &s[4], token.Focused)
	y = field(f, bx, y, colW, "Combined characters, at rest", &s[5], 0)
	y = field(f, bx, y, colW, "Disabled", &s[6], 0)
	_ = field(f, bx, y, colW, "Too long: it scrolls", &s[7], token.Focused)

	card := cell.Rect{X: cx, Y: r.Y + 1, W: r.X + r.W - 3 - cx, H: 15 + d.live.Height()}
	prev := kit.Card(f, card, token.Surface)
	x, w := card.X+2, card.W-4
	y = card.Y + 1
	f.Text(x, y, "Try it", f.Style(ui.TextStrong, 0), w)
	y += 2
	var st token.State
	if d.focused {
		st = token.Focused
	}
	y = field(f, x, y, w, "Session name", &d.live, st)
	if d.said != "" {
		f.TextCut(x, y, d.said, f.Style(ui.TextTone.Tone(ui.Success), 0), w)
	}
	y += 2
	hints := []kit.Hint{{Key: "↑↓", Label: "history"}, {Key: "↵", Label: "save"}, {Key: "esc", Label: "leave"}}
	kit.Hints(f, cell.Rect{X: x, Y: y, W: w, H: 1}, hints, 2)
	y += 2
	keys := []string{"alt ←→ words", "ctrl w delete a word", "shift ←→ select", "ctrl z undo"}
	for _, k := range keys {
		f.TextCut(x, y, k, f.Style(ui.TextFaint, 0), w)
		y++
	}
	f.Restore(prev)
}

type textareaDemo struct {
	live    *kit.Textarea
	focused bool
	sent    []string
	flow    *kit.Textarea
	empty   *kit.Textarea
	ctrl    *kit.Textarea
}

func newTextareaDemo() Demo {
	d := &textareaDemo{focused: true}
	t := kit.NewTextarea()
	t.ID = hit.Key("gallery.textarea.live")
	t.Placeholder = "Reply to the agent"
	t.MinRows, t.MaxRows = 3, 8
	t.History = &behavior.History{}
	t.Insert("Look at the failing test first. The log is here: ")
	t.Paste("=== RUN   TestAttach\n    attach_test.go:88: reply hook raced\n--- FAIL: TestAttach (0.41s)\nFAIL\nexit status 1\n")
	t.Insert(" Then fix the race in the attach hook and run the suite again.\nKeep the change small.")
	t.Select(t.Len()-22, t.Len()-11)
	d.live = t

	d.flow = kit.NewTextarea()
	var sb strings.Builder
	for i := range 14 {
		sb.WriteString("Row ")
		sb.WriteByte(byte('a' + i))
		sb.WriteString(" of a long draft that wraps on its own.\n")
	}
	d.flow.SetValue(strings.TrimSuffix(sb.String(), "\n"))

	d.empty = kit.NewTextarea()
	d.empty.Placeholder = "Write a message. Enter sends, shift+enter starts a new line."

	d.ctrl = kit.NewTextarea()
	d.ctrl.SubmitKey = "ctrl+enter"
	d.ctrl.SetValue("Enter starts a new line here.\nctrl+enter sends.")
	return d
}

func (d *textareaDemo) Update(ev ui.Event) ui.Action {
	if ev.Kind == ui.MouseEvent {
		a := d.live.Update(ev)
		if ev.Mouse.Action == ui.Press {
			d.focused = a.Used()
		}
		return a
	}
	if !d.focused {
		return ui.Action{}
	}
	a := d.live.Update(ev)
	switch a.Kind {
	case ui.Activate:
		if strings.TrimSpace(a.Text) != "" {
			d.sent = append(d.sent, a.Text)
		}
		d.live.Reset()
	case ui.Dismiss:
		d.focused = false
	}
	return a
}

func (d *textareaDemo) Draw(f *ui.Frame, r cell.Rect) {
	leftW := r.W*3/5 - 4
	x, w := r.X+5, leftW-4
	shown := d.sent[max(len(d.sent)-3, 0):]
	rows := d.live.Rows(w)
	card := cell.Rect{X: r.X + 3, Y: r.Y + 1, W: leftW, H: min(r.H-3, 9+2*len(shown)+rows)}
	prev := kit.Card(f, card, token.Surface)
	y := card.Y + 1
	f.Text(x, y, "Reply", f.Style(ui.TextStrong, 0), w)
	f.TextR(card.X+card.W-2, y, "agent: build", f.Style(ui.TextFaint, 0))
	y += 2
	for _, m := range shown {
		line, _, _ := strings.Cut(m, "\n")
		kit.Badge(f, x, y, "you", ui.Accent)
		f.TextCut(x+6, y, line, f.Style(ui.TextInk, 0), w-6)
		y += 2
	}
	var st token.State
	if d.focused {
		st = token.Focused
	}
	tr := cell.Rect{X: x, Y: y + 1, W: w, H: rows}
	d.live.Draw(f, tr, st)
	y = tr.Y + tr.H + 2
	if n := d.live.Notice(); n != "" {
		y++
	}
	kit.Hints(f, cell.Rect{X: x, Y: y, W: w, H: 1}, []kit.Hint{
		{Key: "↵", Label: "send", Priority: 3},
		{Key: "shift ↵", Label: "new line", Priority: 3},
		{Key: "ctrl e", Label: "open the paste", Priority: 1},
		{Key: "esc", Label: "leave", Priority: 2},
	}, 2)
	f.Restore(prev)

	rx := card.X + card.W + 4
	rw := r.X + r.W - 3 - rx
	y = r.Y + 1
	f.Text(rx, y, "Overflow scrolls, with a thin thumb", f.Style(ui.TextMuted, 0), rw)
	d.flow.Draw(f, cell.Rect{X: rx, Y: y + 2, W: rw, H: 5}, 0)
	y += 9
	f.Text(rx, y, "Empty, at rest", f.Style(ui.TextMuted, 0), rw)
	d.empty.Draw(f, cell.Rect{X: rx, Y: y + 2, W: rw, H: 3}, 0)
	y += 7
	f.Text(rx, y, "Submit on ctrl+enter", f.Style(ui.TextMuted, 0), rw)
	d.ctrl.Draw(f, cell.Rect{X: rx, Y: y + 2, W: rw, H: 3}, 0)
}
