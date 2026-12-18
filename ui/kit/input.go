package kit

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	slotInput        = ui.DefineSlot("input", ui.Spec{Fg: ui.Ink, Bg: ui.Fill})
	slotInputHolder  = ui.DefineSlot("input.placeholder", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
	slotInputIcon    = ui.DefineSlot("input.icon", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
	slotInputFocus   = ui.DefineSlot("input.icon.focus", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent})
	slotInputBad     = ui.DefineSlot("input.icon.invalid", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Danger})
	slotInputCaret   = ui.DefineSlot("input.caret", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent})
	slotInputBlock   = ui.DefineSlot("input.caret.block", ui.Spec{Fg: ui.OnSolid, Bg: ui.Solid, Tone: ui.Accent})
	slotInputSel     = ui.DefineSlot("input.selection", ui.Spec{Fg: ui.Ink, Bg: ui.Fill})
	slotInputMore    = ui.DefineSlot("input.more", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
	slotInputMessage = ui.DefineSlot("input.message", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Danger})
	slotInputFrame   = ui.DefineSlot("input.frame", ui.Spec{Fg: ui.Border, Bg: ui.Fill})
	slotInputRing    = ui.DefineSlot("input.frame.focus", ui.Spec{Fg: ui.Ring, Bg: ui.Fill})
)

// Input is a one-line text field: a sunken well with half-block lips, an
// optional icon, the text, a caret and a selection. It edits through
// behavior.TextEdit, so it is grapheme-aware and has readline keys, word
// moves, selection, and undo and redo. With a History, up and down walk the
// entries sent before.
//
// The zero value is an empty field. State lives in the model: keep the
// Input in it and give it every event.
type Input struct {
	behavior.TextEdit
	// History, when set, is walked with up and down, and takes the value on
	// enter.
	History *behavior.History
	// ID names the field's hit region. Zero adds no region.
	ID hit.ID
	// Icon is drawn at the left, muted, in the accent when focused. Zero
	// draws none.
	Icon rune
	// Placeholder is drawn in an empty field.
	Placeholder string
	// Mask draws every character as this rune, for a secret. Set it with
	// Secret on the TextEdit, so copy and cut do nothing.
	Mask rune
	// Validate checks the value after each change. A message that is not
	// empty marks the field invalid and is drawn under it; enter then does
	// not activate.
	Validate func(string) string
	// Disabled draws the field faint and ignores events.
	Disabled bool
	// Cursor says how the field shows its caret. The zero value uses the
	// terminal's own cursor when the host shows one, and draws a caret when
	// it does not.
	Cursor ui.CursorMode
	// CursorStyle is the shape and the blink of the caret.
	CursorStyle ui.CursorStyle
	// Name is the ref an agent reads the field by. A masked field gives
	// agents its kind and label only.
	Name string
	// Quiet leaves the validation message out of Draw, for a Field that
	// draws it under the control.
	Quiet bool

	message  string
	touched  bool
	off      int
	text     cell.Rect
	press    behavior.Drag
	dragAt   int
	shake    motion.Tween
	shakeNow bool
	blink    blink
}

// Message is the validation message, empty when the value is valid or the
// field was not changed yet.
func (in *Input) Message() string {
	if !in.touched {
		return ""
	}
	return in.message
}

// Reject checks the value now, as enter does. An invalid value shows its
// message and shakes the field. It reports whether the value is valid.
func (in *Input) Reject() bool {
	if in.Validate == nil {
		return true
	}
	in.message = in.Validate(in.Value())
	if in.message == "" {
		return true
	}
	in.touched = true
	in.shakeNow = true
	return false
}

// Invalid reports whether the value fails Validate.
func (in *Input) Invalid() bool { return in.Validate != nil && in.Validate(in.Value()) != "" }

// Height is the rows Draw uses below the top of r: the field, and two more
// for the message when there is one (the bottom lip and the message line).
func (in *Input) Height() int {
	if in.Message() != "" && !in.Quiet {
		return 3
	}
	return 1
}

// Update handles one event and returns what the model should do: Activate
// on enter with the value in Text, Dismiss on esc, Change when the value
// changed, Copy and Cut with the text, Handled for a caret move, or None
// for an event the field does not use.
func (in *Input) Update(ev ui.Event) ui.Action {
	if in.Disabled {
		return ui.Action{}
	}
	in.SingleLine = true
	if in.Mask != 0 {
		in.Secret = true
	}
	switch ev.Kind {
	case ui.PasteEvent:
		if in.Paste(ev.Text) {
			return in.changed()
		}
		return ui.Action{Kind: ui.Handled}
	case ui.MouseEvent:
		return in.mouse(ev.Mouse)
	case ui.KeyEvent:
	default:
		return ui.Action{}
	}
	switch ev.Key {
	case "enter":
		if in.Validate != nil {
			in.message = in.Validate(in.Value())
			if in.message != "" {
				in.touched = true
				in.shakeNow = true
				return ui.Action{Kind: ui.Handled}
			}
		}
		v := in.Value()
		if in.History != nil {
			in.History.Add(in.Draft())
		}
		return ui.Action{Kind: ui.Activate, Text: v}
	case "esc", "escape":
		return ui.Action{Kind: ui.Dismiss}
	}
	r := in.Key(ev.Key, ev.Text)
	return in.result(r)
}

func (in *Input) result(r behavior.Result) ui.Action {
	switch r.Intent {
	case behavior.IntentCopy:
		return ui.Action{Kind: ui.Copy, Text: in.Clip()}
	case behavior.IntentPaste:
		return ui.Action{Kind: ui.Paste}
	case behavior.IntentCut:
		in.validate()
		return ui.Action{Kind: ui.Cut, Text: in.Clip()}
	case behavior.IntentEdgeUp, behavior.IntentEdgeDown:
		if in.History != nil && behavior.StepHistory(&in.TextEdit, in.History, r.Intent) {
			return in.changed()
		}
		return ui.Action{}
	}
	if r.Changed {
		if in.History != nil {
			in.History.End()
		}
		return in.changed()
	}
	if r.Handled {
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (in *Input) changed() ui.Action {
	in.touched = true
	in.validate()
	return ui.Action{Kind: ui.Change, Text: in.Value()}
}

func (in *Input) validate() {
	if in.Validate != nil {
		in.message = in.Validate(in.Value())
	}
}

func (in *Input) mouse(m ui.Mouse) ui.Action {
	t := in.text
	inside := m.X >= t.X-1 && m.X < t.X+t.W+1 && m.Y == t.Y
	switch {
	case m.Action == ui.Press && m.Button == ui.Left && inside:
		in.press.Press(m.X, m.Y)
		in.place(m.X-t.X+in.off, m.Count, m.Mod&ui.Shift != 0)
		return ui.Action{Kind: ui.Handled}
	case m.Action == ui.Motion && in.press.Held:
		if !in.press.Move(m.X, m.Y) {
			return ui.Action{Kind: ui.Handled}
		}
		col := m.X - t.X + in.off
		switch behavior.Edge(m.X, t.X, t.X+t.W) {
		case -1:
			col = in.off - 1
		case 1:
			col = in.off + t.W
		}
		if in.Mask != 0 {
			in.dragMasked(col)
		} else {
			in.Drag(0, col)
		}
		return ui.Action{Kind: ui.Handled}
	case m.Action == ui.Release && in.press.Release():
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (in *Input) place(col, count int, shift bool) {
	if in.Mask == 0 {
		in.Click(0, col, count, shift)
		return
	}
	if count >= 2 {
		in.SelectAll()
		return
	}
	in.dragAt = in.Offset(min(max(col, 0), len(in.Glyphs())))
	in.SetCaret(in.dragAt)
}

func (in *Input) dragMasked(col int) {
	in.Select(in.dragAt, in.Offset(min(max(col, 0), len(in.Glyphs()))))
}

// Draw draws the field in r, on the context ground. The field is r's first
// row; its lips take the rows above and below it, and a validation message
// goes on the row after the lower lip. st adds Hover, Focused and Disabled;
// focus also comes from the frame (Frame.Focused of ID).
func (in *Input) Draw(f *ui.Frame, r cell.Rect, st token.State) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	r.H = 1
	in.SingleLine = true
	if in.ID != 0 {
		if f.Hovered(in.ID) {
			st |= token.Hover
		}
		if f.Focused(in.ID) {
			st |= token.Focused
		}
		f.Region(hit.Region{Rect: r, ID: in.ID, Kind: hit.Text, Cursor: hit.CursorText, Focusable: true})
	}
	if in.Disabled {
		st = st&^(token.Hover|token.Focused|token.Pressed) | token.Disabled
	}
	focused := st&token.Focused != 0
	r.X += in.shakeOffset(f)
	g := well(f, f.G)
	if f.Flat() {
		in.flatFrame(f, r, focused)
	} else {
		f.LipsIn(r, g, st&token.Hover)
	}
	prev := f.On(g, st&(token.Hover|token.Disabled))
	f.FillSlot(r, slotInput, 0)
	x := r.X + 1
	if in.Icon != 0 {
		s := slotInputIcon
		switch {
		case in.Message() != "":
			s = slotInputBad
		case focused:
			s = slotInputFocus
		}
		f.Set(x, r.Y, in.Icon, f.Style(s, 0))
		x += 2
	}
	in.text = cell.Rect{X: x, Y: r.Y, W: max(r.X+r.W-1-x, 1), H: 1}
	in.drawText(f, in.text, focused)
	f.Restore(prev)
	if f.Reporting() {
		in.report(f, r, focused)
	}
	if msg := in.Message(); msg != "" && !in.Quiet {
		f.TextCut(r.X+1, r.Y+2, msg, f.Style(slotInputMessage, 0), r.W-1)
	}
}

func (in *Input) flatFrame(f *ui.Frame, r cell.Rect, focused bool) {
	s := slotInputFrame
	if focused {
		s = slotInputRing
	}
	st := f.Style(s, 0)
	gl := f.Glyph.Frame
	x0, x1 := r.X-1, r.X+r.W
	f.Set(x0, r.Y-1, gl[0], st)
	f.Set(x1, r.Y-1, gl[1], st)
	f.Set(x0, r.Y+1, gl[2], st)
	f.Set(x1, r.Y+1, gl[3], st)
	for x := x0 + 1; x < x1; x++ {
		f.Set(x, r.Y-1, gl[4], st)
		f.Set(x, r.Y+1, gl[4], st)
	}
	f.Set(x0, r.Y, gl[5], st)
	f.Set(x1, r.Y, gl[5], st)
}

func (in *Input) width(g behavior.Glyph) int {
	if in.Mask != 0 {
		return 1
	}
	return int(g.W)
}

func (in *Input) drawText(f *ui.Frame, t cell.Rect, focused bool) {
	gs := in.Glyphs()
	c := caretFor(f, focused, in.Cursor, in.CursorStyle, &in.blink, in.Ver())
	if len(gs) == 0 {
		if focused && !c.terminal {
			if c.drawn {
				c.past(f, t.X, t.Y)
			}
			f.TextCut(t.X+1, t.Y, in.Placeholder, f.Style(slotInputHolder, 0), t.W-1)
		} else {
			f.TextCut(t.X, t.Y, in.Placeholder, f.Style(slotInputHolder, 0), t.W)
		}
		if c.terminal {
			f.CursorStyled(t.X, t.Y, c.style)
		}
		in.off = 0
		return
	}
	caret := in.Caret()
	cc, total := 0, 0
	for _, g := range gs {
		if int(g.Off) < caret {
			cc += in.width(g)
		}
		total += in.width(g)
	}
	room := t.W - 1
	switch {
	case total <= room:
		in.off = 0
	case cc < in.off+1 && in.off > 0:
		in.off = max(cc-1, 0)
	case cc > in.off+room-1:
		in.off = cc - room + 1
	}
	in.off = min(in.off, max(total-room, 0))
	lo, hi, sel := in.Selection()
	text := f.Style(slotInput, 0)
	selSt := f.Style(slotInputSel, token.Selected|token.Focused)
	if !focused {
		selSt = f.Style(slotInputSel, token.Selected)
	}
	col := 0
	caretDrawn := false
	for i, g := range gs {
		w := in.width(g)
		x := t.X + col - in.off
		col += w
		if x < t.X || x+w > t.X+t.W {
			continue
		}
		st := text
		on := int(g.Off)
		if sel && on >= lo && on < hi {
			st = selSt
		}
		if c.drawn && on == caret && !sel {
			st = c.on(f)
			caretDrawn = true
		}
		if in.Mask != 0 {
			f.Set(x, t.Y, in.Mask, st)
			continue
		}
		if g.Kind == behavior.GlyphTab || g.Kind == behavior.GlyphSpace {
			f.Fill(cell.Rect{X: x, Y: t.Y, W: w, H: 1}, st)
			continue
		}
		f.Text(x, t.Y, in.Cluster(i), st, w)
	}
	cx := t.X + cc - in.off
	if c.terminal {
		f.CursorStyled(cx, t.Y, c.style)
	} else if c.drawn && !caretDrawn && !sel {
		c.past(f, cx, t.Y)
	}
	more := f.Style(slotInputMore, 0)
	if in.off > 0 {
		f.Set(t.X, t.Y, f.Glyph.Ellipsis, more)
	}
	if total-in.off > room {
		f.Set(t.X+t.W-1, t.Y, f.Glyph.Ellipsis, more)
	}
}

var shakeSteps = [...]int{0, 1, -1, 1, -1, 0}

func (in *Input) shakeOffset(f *ui.Frame) int {
	if in.shakeNow {
		in.shakeNow = false
		if f.Motion == motion.Full {
			in.shake = motion.Tween{From: 0, To: 1, Start: f.Now, Dur: motion.Slow}
		}
	}
	if in.shake.Dur == 0 || in.shake.Done(f.Now) {
		return 0
	}
	p := in.shake.Progress(f.Now)
	n := len(shakeSteps)
	k := min(int(p*float64(n)), n-1)
	if k < n-1 {
		f.Wake(in.shake.Start.Add((in.shake.Dur*time.Duration(k+1) + time.Duration(n-1)) / time.Duration(n)))
	}
	return shakeSteps[k]
}

func well(f *ui.Frame, g token.Ground) token.Ground {
	d := g - 1
	switch g {
	case token.Canvas, token.Sunken:
		d = token.Sunken
	case token.Surface:
		d = token.Canvas
	}
	if f.Flat() || f.Theme.Distinct(f.Theme.Fill(d, 0).Bg, f.Theme.Fill(g, 0).Bg) {
		return d
	}
	if g == token.Canvas || g == token.Sunken {
		return token.Surface
	}
	return min(g+1, token.Overlay)
}
