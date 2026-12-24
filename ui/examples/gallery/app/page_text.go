package app

import (
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "input", Order: 30, New: newInputDemo})
	register(Page{Name: "textarea", Order: 31, New: newTextareaDemo})
}

func field(f *ui.Frame, x, y, w int, label string, in *kit.Input, st token.State) int {
	f.TextCut(x, y, label, f.Style(ui.TextMuted, 0), w)
	in.Draw(f, cell.Rect{X: x, Y: y + 2, W: w, H: 1}, st)
	return y + 3 + in.Height()
}

type inputDemo struct {
	states  [8]kit.Input
	live    kit.Input
	caret   caretPicker
	focused bool
	said    string
	cols    []cell.Rect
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
	for i := range s {
		s[i].Cursor = ui.CursorDrawn
	}

	h := &behavior.History{}
	for _, v := range []string{"build", "review-queue", "fix-flaky-attach"} {
		h.AddText(v)
	}
	d.live = kit.Input{ID: hit.Key("gallery.input.live"), Icon: '›', Placeholder: "Name the session", History: h, Validate: minThree}
	d.live.SetValue("agents")
	d.caret = newCaretPicker("input")
	return d
}

func (d *inputDemo) Update(ev ui.Event) ui.Action {
	if a := d.caret.Update(ev); a.Used() {
		d.live.Cursor, d.live.CursorStyle = d.caret.Cursor()
		return a
	}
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

var inputLabels = [8]string{"Rest, with a placeholder", "Focused, the caret on a letter", "A selection", "Invalid, with its message", "A secret", "Combined characters, at rest", "Disabled", "Too long: it scrolls"}

var inputStates = [8]token.State{0, token.Focused, token.Focused, token.Focused, token.Focused, 0, 0, token.Focused}

var (
	inputColItems  = [3]layout.Item{{Min: 24, Max: 40, Grow: 1, Priority: 3}, {Min: 24, Max: 40, Grow: 1, Priority: 1}, {Min: 30, Max: 48, Grow: 1, Priority: 2}}
	inputKeyHints  = []kit.Hint{{Key: "↑↓", Label: "history", Priority: 1}, {Key: "↵", Label: "save", Priority: 3}, {Key: "esc", Label: "leave", Priority: 2}}
	inputHelpLines = [4]string{"ctrl a select all", "shift ←→ select", "alt ←→ words", "ctrl z undo, ctrl y redo"}
	taColItems     = [2]layout.Item{{Min: 36, Grow: 3, Priority: 2}, {Min: 26, Grow: 2, Priority: 1}}
	taRowItems     = [3]layout.Item{{Min: 8, Max: 8, Priority: 3}, {Min: 6, Max: 6, Priority: 2}, {Min: 6, Max: 6, Priority: 1}}
	taKeyHints     = []kit.Hint{
		{Key: "↵", Label: "send", Priority: 3},
		{Key: "shift ↵", Label: "new line", Priority: 3},
		{Key: "ctrl e", Label: "open the paste", Priority: 1},
		{Key: "esc", Label: "leave", Priority: 2},
	}
)

func (d *inputDemo) Draw(f *ui.Frame, r cell.Rect) {
	in := layout.Inset(r, 0, 3, 0, 3)
	d.cols = layout.Row(in, 3, inputColItems[:], d.cols)
	s := &d.states
	for c := range 2 {
		col := d.cols[c]
		if col.Empty() {
			continue
		}
		y := col.Y
		for i := c * 4; i < c*4+4; i++ {
			if y+3+s[i].Height() > col.Y+col.H {
				break
			}
			y = field(f, col.X, y, col.W, inputLabels[i], &s[i], inputStates[i])
		}
	}
	C := d.cols[2]
	if C.Empty() {
		return
	}
	card := cell.Rect{X: C.X, Y: C.Y, W: C.W, H: min(C.H, 15+d.live.Height())}
	prev := kit.Card(f, card, token.Surface)
	x, w := card.X+2, card.W-4
	y := card.Y + 1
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
	textHints(f, cell.Rect{X: x, Y: y, W: w, H: 1}, inputKeyHints, 2)
	y += 2
	for _, k := range inputHelpLines {
		if y >= card.Y+card.H {
			break
		}
		f.TextCut(x, y, k, f.Style(ui.TextFaint, 0), w)
		y++
	}
	f.Restore(prev)
	d.caret.Draw(f, cell.Rect{X: C.X, Y: card.Y + card.H + 2, W: C.W, H: C.Y + C.H - card.Y - card.H - 2})
}

type textareaDemo struct {
	live       *kit.Textarea
	caret      caretPicker
	focused    bool
	sent       []string
	flow       *kit.Textarea
	empty      *kit.Textarea
	ctrl       *kit.Textarea
	cols, rows []cell.Rect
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
	d.caret = newCaretPicker("textarea")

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
	if a := d.caret.Update(ev); a.Used() {
		d.live.Cursor, d.live.CursorStyle = d.caret.Cursor()
		return a
	}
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
	d.cols = layout.Row(layout.Inset(r, 0, 3, 0, 3), 4, taColItems[:], d.cols)
	L := d.cols[0]
	x, w := L.X+2, L.W-4
	shown := d.sent[max(len(d.sent)-3, 0):]
	rows := min(d.live.Rows(w), max(L.H-9-2*len(shown), 1))
	card := cell.Rect{X: L.X, Y: L.Y, W: L.W, H: min(L.H, 9+2*len(shown)+rows)}
	prev := kit.Card(f, card, token.Surface)
	y := card.Y + 1
	f.Text(x, y, "Reply", f.Style(ui.TextStrong, 0), w)
	if w >= 20 {
		f.TextR(card.X+card.W-2, y, "agent: build", f.Style(ui.TextFaint, 0))
	}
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
	if y < card.Y+card.H {
		textHints(f, cell.Rect{X: x, Y: y, W: w, H: 1}, taKeyHints, 2)
	}
	f.Restore(prev)
	d.caret.Draw(f, cell.Rect{X: L.X, Y: card.Y + card.H + 2, W: min(L.W, 40), H: L.Y + L.H - card.Y - card.H - 2})

	R := d.cols[1]
	if R.Empty() {
		return
	}
	d.rows = layout.Column(R, 1, taRowItems[:], d.rows)
	parts := [3]struct {
		label string
		t     *kit.Textarea
		h     int
	}{{"Overflow scrolls, with a thin thumb", d.flow, 5}, {"Empty, at rest", d.empty, 3}, {"Submit on ctrl+enter", d.ctrl, 3}}
	for i, p := range parts {
		s := d.rows[i]
		if s.Empty() {
			continue
		}
		f.TextCut(s.X, s.Y, p.label, f.Style(ui.TextMuted, 0), s.W)
		p.t.Draw(f, cell.Rect{X: s.X, Y: s.Y + 2, W: s.W, H: p.h}, 0)
	}
}
