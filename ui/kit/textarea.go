package kit

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

var (
	slotChip      = ui.DefineSlot("textarea.chip", ui.Spec{Fg: ui.Text, Bg: ui.Tint, Tone: ui.Accent})
	slotChipCap   = ui.DefineSlot("textarea.chip.cap", ui.Spec{Fg: ui.Tint, Bg: ui.Fill, Tone: ui.Accent})
	slotChipOn    = ui.DefineSlot("textarea.chip.on", ui.Spec{Fg: ui.OnSolid, Bg: ui.Solid, Tone: ui.Accent})
	slotChipOnCap = ui.DefineSlot("textarea.chip.on.cap", ui.Spec{Fg: ui.Solid, Bg: ui.Fill, Tone: ui.Accent})
	slotThumb     = ui.DefineSlot("textarea.thumb", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
	slotNotice    = ui.DefineSlot("textarea.notice", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Warning})
)

// Defaults for a Textarea made with NewTextarea.
const (
	DefaultChipLines = 3
	DefaultChipChars = 800
	DefaultMaxRows   = 8
)

// Textarea is a multi-line text field: soft wrap, a scroll area with a thin
// thumb when the text overflows, and chips for large pastes. It edits
// through behavior.TextEdit with the WordSpace rule, as prose wants.
//
// Enter sends (Activate) and ctrl+j, shift+enter and alt+enter type a line
// break, unless SubmitKey names another key; then enter types a line break.
// A backslash before enter also makes a line break, as in a shell.
//
// The zero value works with chips off. NewTextarea turns them on.
type Textarea struct {
	behavior.TextEdit
	// History, when set, is walked with up on the first row and down on the
	// last, and takes the value on send.
	History *behavior.History
	// ID names the field's hit region. Zero adds no region.
	ID hit.ID
	// Placeholder is drawn in an empty field.
	Placeholder string
	// SubmitKey is the key that sends: "" is enter. Another key, such as
	// "ctrl+enter" or "alt+enter", frees enter to type a line break.
	SubmitKey string
	// MinRows and MaxRows bound the height Rows asks for: it grows with the
	// text from MinRows to MaxRows, then scrolls. Zero MinRows is 1, zero
	// MaxRows is DefaultMaxRows.
	MinRows, MaxRows int
	// Disabled draws the field faint and ignores events.
	Disabled bool
	// StripInvisible removes invisible characters on send and holds the send
	// once, with a notice, so the person reads what is left. NewTextarea
	// turns it on.
	StripInvisible bool
	// Cursor says how the field shows its caret. The zero value uses the
	// terminal's own cursor when the host shows one, and draws a caret when
	// it does not.
	Cursor ui.CursorMode
	// CursorStyle is the shape and the blink of the caret.
	CursorStyle ui.CursorStyle
	// Pad is the blank columns between each side of the field and its text,
	// past the one column every field keeps. A composer sets it to look
	// roomy, so it draws no second box around the field.
	Pad int

	blink  blink
	top    int
	follow uint64
	text   cell.Rect
	press  behavior.Drag
	thumb  bool
}

// NewTextarea is a Textarea with chips for pastes over DefaultChipLines
// lines or DefaultChipChars characters.
func NewTextarea() *Textarea {
	t := &Textarea{}
	t.Words = behavior.WordSpace
	t.ChipLines, t.ChipChars = DefaultChipLines, DefaultChipChars
	t.StripInvisible = true
	return t
}

// Rows is the height the field wants at width w, the width Draw is given:
// the rows of its text, held between MinRows and MaxRows.
func (t *Textarea) Rows(w int) int {
	t.SetWidth(textWidth(w - 2*max(t.Pad, 0)))
	n := len(t.TextEdit.Rows())
	lo := max(t.MinRows, 1)
	hi := t.MaxRows
	if hi <= 0 {
		hi = DefaultMaxRows
	}
	return min(max(n, lo), max(hi, lo))
}

func textWidth(w int) int { return max(w-3, 1) }

func (t *Textarea) submitKey() string {
	if t.SubmitKey == "" {
		return "enter"
	}
	return t.SubmitKey
}

// Update handles one event and returns what the model should do: Activate
// on the submit key with the value in Text, Dismiss on esc, Change when the
// value changed, Copy and Cut with the text, Handled for a caret move or a
// scroll, or None for an event the field does not use.
func (t *Textarea) Update(ev ui.Event) ui.Action {
	if t.Disabled {
		return ui.Action{}
	}
	t.SingleLine = false
	switch ev.Kind {
	case ui.PasteEvent:
		if t.Paste(ev.Text) {
			return t.result(behavior.Result{Changed: true})
		}
		return ui.Action{Kind: ui.Handled}
	case ui.MouseEvent:
		return t.mouse(ev.Mouse)
	case ui.KeyEvent:
	default:
		return ui.Action{}
	}
	sk := t.submitKey()
	switch {
	case ev.Key == sk:
		if sk == "enter" && t.backslashBreak() {
			return t.result(behavior.Result{Changed: true})
		}
		if t.StripInvisible && t.TextEdit.StripInvisible() > 0 {
			return t.result(behavior.Result{Changed: true})
		}
		v := t.Value()
		if t.History != nil {
			t.History.Add(t.Draft())
		}
		return ui.Action{Kind: ui.Activate, Text: v}
	case ev.Key == "enter":
		return t.result(t.Key("ctrl+j", ""))
	case ev.Key == "esc" || ev.Key == "escape":
		return ui.Action{Kind: ui.Dismiss}
	case ev.Key == "pgup" || ev.Key == "pgdown" || ev.Key == "shift+pgup" || ev.Key == "shift+pgdown":
		return t.page(ev.Key)
	}
	return t.result(t.Key(ev.Key, ev.Text))
}

func (t *Textarea) backslashBreak() bool {
	c := t.Caret()
	v := t.Len()
	if c == 0 || c > v {
		return false
	}
	t.Key("shift+left", "")
	if t.SelectedText() != "\\" {
		t.SetCaret(c)
		return false
	}
	t.Insert("\n")
	return true
}

func (t *Textarea) page(key string) ui.Action {
	n := max(t.text.H-1, 1)
	dir := "down"
	if key == "pgup" || key == "shift+pgup" {
		dir = "up"
	}
	if key[0] == 's' {
		dir = "shift+" + dir
	}
	for range n {
		if r := t.Key(dir, ""); r.Intent != behavior.IntentNone {
			break
		}
	}
	return ui.Action{Kind: ui.Handled}
}

func (t *Textarea) result(r behavior.Result) ui.Action {
	if r.Changed && t.History != nil {
		t.History.End()
	}
	switch r.Intent {
	case behavior.IntentCopy:
		return ui.Action{Kind: ui.Copy, Text: t.Clip()}
	case behavior.IntentPaste:
		return ui.Action{Kind: ui.Paste}
	case behavior.IntentCut:
		return ui.Action{Kind: ui.Cut, Text: t.Clip()}
	case behavior.IntentEdgeUp, behavior.IntentEdgeDown:
		if t.History != nil && behavior.StepHistory(&t.TextEdit, t.History, r.Intent) {
			return t.changed()
		}
		return ui.Action{Kind: ui.Handled}
	}
	if r.Changed {
		return t.changed()
	}
	if r.Handled {
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (t *Textarea) changed() ui.Action { return ui.Action{Kind: ui.Change, Text: t.Value()} }

func (t *Textarea) mouse(m ui.Mouse) ui.Action {
	r := t.text
	inside := m.X >= r.X-1 && m.X <= r.X+r.W && m.Y >= r.Y && m.Y < r.Y+r.H
	switch {
	case m.Action == ui.Wheel && inside:
		switch m.Button {
		case ui.WheelUp:
			t.top = max(t.top-3, 0)
		case ui.WheelDown:
			t.top = min(t.top+3, max(len(t.TextEdit.Rows())-r.H, 0))
		default:
			return ui.Action{}
		}
		return ui.Action{Kind: ui.Handled}
	case m.Action == ui.Press && m.Button == ui.Left && inside:
		if t.thumb && m.X == r.X+r.W {
			t.scrollTo(m.Y - r.Y)
			return ui.Action{Kind: ui.Handled}
		}
		t.press.Press(m.X, m.Y)
		t.Click(m.Y-r.Y+t.top, m.X-r.X, m.Count, m.Mod&ui.Shift != 0)
		t.follow = t.Ver()
		return ui.Action{Kind: ui.Handled}
	case m.Action == ui.Motion && t.press.Held:
		if !t.press.Move(m.X, m.Y) {
			return ui.Action{Kind: ui.Handled}
		}
		rows := len(t.TextEdit.Rows())
		switch behavior.Edge(m.Y, r.Y, r.Y+r.H) {
		case -1:
			t.top = max(t.top-1, 0)
		case 1:
			t.top = min(t.top+1, max(rows-r.H, 0))
		}
		t.Drag(min(max(m.Y-r.Y, 0), r.H-1)+t.top, m.X-r.X)
		t.follow = t.Ver()
		return ui.Action{Kind: ui.Handled}
	case m.Action == ui.Release && t.press.Release():
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (t *Textarea) scrollTo(y int) {
	rows := len(t.TextEdit.Rows())
	h := t.text.H
	if h <= 1 {
		return
	}
	t.top = min(max(y*(rows-h)/(h-1), 0), max(rows-h, 0))
}

// Draw draws the field in r, on the context ground. The text takes r; the
// lips take the rows above and below it. A notice from the editor, such as
// a paste over the size limit, goes on the row after the lower lip. st adds
// Hover, Focused and Disabled; focus also comes from the frame (Frame.Focused
// of ID).
func (t *Textarea) Draw(f *ui.Frame, r cell.Rect, st token.State) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	t.SingleLine = false
	if t.ID != 0 {
		if f.Hovered(t.ID) {
			st |= token.Hover
		}
		if f.Focused(t.ID) {
			st |= token.Focused
		}
		f.Region(hit.Region{Rect: r, ID: t.ID, Kind: hit.Text, Cursor: hit.CursorText, Focusable: true})
	}
	if t.Disabled {
		st = st&^(token.Hover|token.Focused|token.Pressed) | token.Disabled
	}
	focused := st&token.Focused != 0
	g := f.Well(f.G)
	if f.Flat() {
		flatBox(f, r, focused)
	} else {
		f.LipsIn(r, g, st&token.Hover)
	}
	prev := f.On(g, st&(token.Hover|token.Disabled))
	f.FillSlot(r, slotInput, 0)
	pad := min(max(t.Pad, 0), max(r.W-4, 0)/2)
	t.text = cell.Rect{X: r.X + 1 + pad, Y: r.Y, W: textWidth(r.W - 2*pad), H: r.H}
	t.SetWidth(t.text.W)
	t.drawRows(f, focused)
	f.Restore(prev)
	if n := t.Notice(); n != "" {
		f.TextCut(r.X+1, r.Y+r.H+1, n, f.Style(slotNotice, 0), r.W-1)
	}
}

func flatBox(f *ui.Frame, r cell.Rect, focused bool) {
	s := slotInputFrame
	if focused {
		s = slotInputRing
	}
	st := f.Style(s, 0)
	gl := f.Glyph.Frame
	x0, x1 := r.X-1, r.X+r.W
	y0, y1 := r.Y-1, r.Y+r.H
	f.Set(x0, y0, gl[0], st)
	f.Set(x1, y0, gl[1], st)
	f.Set(x0, y1, gl[2], st)
	f.Set(x1, y1, gl[3], st)
	for x := x0 + 1; x < x1; x++ {
		f.Set(x, y0, gl[4], st)
		f.Set(x, y1, gl[4], st)
	}
	for y := r.Y; y < y1; y++ {
		f.Set(x0, y, gl[5], st)
		f.Set(x1, y, gl[5], st)
	}
}

func (t *Textarea) drawRows(f *ui.Frame, focused bool) {
	tr := t.text
	rows := t.TextEdit.Rows()
	c := caretFor(f, focused, t.Cursor, t.CursorStyle, &t.blink, t.Ver())
	if t.Empty() {
		t.top = 0
		x := tr.X
		if focused && !c.terminal {
			if c.drawn {
				c.past(f, x, tr.Y)
			}
			x++
		}
		if c.terminal {
			f.CursorStyled(tr.X, tr.Y, c.style)
		}
		f.TextCut(x, tr.Y, t.Placeholder, f.Style(slotInputHolder, 0), tr.X+tr.W-x)
		return
	}
	crow, ccol := t.CaretRow()
	if v := t.Ver(); v != t.follow {
		t.follow = v
		switch {
		case crow < t.top:
			t.top = crow
		case crow >= t.top+tr.H:
			t.top = crow - tr.H + 1
		}
	}
	t.top = min(t.top, max(len(rows)-tr.H, 0))
	gs := t.Glyphs()
	lo, hi, sel := t.Selection()
	caret := t.Caret()
	text := f.Style(slotInput, 0)
	selSt := f.Style(slotInputSel, token.Selected|token.Focused)
	if !focused {
		selSt = f.Style(slotInputSel, token.Selected)
	}
	caretDrawn := false
	for vr := 0; vr < tr.H && t.top+vr < len(rows); vr++ {
		row := rows[t.top+vr]
		y := tr.Y + vr
		col := 0
		run, runX, runW := -1, 0, 0
		var runSt uint16
		for i := row.Start; i < row.End; i++ {
			g := gs[i]
			x := tr.X + col
			w := min(int(g.W), tr.W)
			if x+w > tr.X+tr.W {
				break
			}
			col += int(g.W)
			on := int(g.Off)
			st := text
			if sel && on >= lo && on < hi {
				st = selSt
			}
			if c.drawn && !sel && on == caret {
				st = c.on(f)
				caretDrawn = true
			}
			plain := g.Kind != behavior.GlyphChip && g.Kind != behavior.GlyphTab
			if run >= 0 && (!plain || st != runSt) {
				f.Text(runX, y, t.Clusters(run, i), runSt, runW)
				run = -1
			}
			switch {
			case plain && run < 0:
				run, runX, runW, runSt = i, x, w, st
			case plain:
				runW += w
			case g.Kind == behavior.GlyphChip:
				t.drawChip(f, x, y, g, w, sel && on >= lo && on < hi || focused && on+4 == caret)
			default:
				f.Fill(cell.Rect{X: x, Y: y, W: w, H: 1}, st)
			}
		}
		if run >= 0 {
			f.Text(runX, y, t.Clusters(run, row.End), runSt, runW)
		}
		if sel && row.End < len(gs) && gs[row.End].Kind == behavior.GlyphNewline {
			if on := int(gs[row.End].Off); on >= lo && on < hi && col < tr.W {
				f.Set(tr.X+col, y, ' ', selSt)
			}
		}
	}
	if focused && crow >= t.top && crow < t.top+tr.H {
		cx, cy := tr.X+min(ccol, tr.W), tr.Y+crow-t.top
		switch {
		case c.terminal:
			f.CursorStyled(cx, cy, c.style)
		case c.drawn && !caretDrawn && !sel:
			c.past(f, cx, cy)
		}
	}
	t.thumb = len(rows) > tr.H
	if t.thumb {
		t.drawThumb(f, len(rows))
	}
}

func (t *Textarea) drawChip(f *ui.Frame, x, y int, g behavior.Glyph, w int, on bool) {
	c, _ := t.ChipAt(g)
	body, cp := slotChip, slotChipCap
	if on {
		body, cp = slotChipOn, slotChipOnCap
	}
	bs := f.Style(body, 0)
	if f.Flat() {
		f.Set(x, y, '[', bs)
		f.Text(x+1, y, c.Label, bs, w-2)
		f.Set(x+w-1, y, ']', bs)
		return
	}
	cs := f.Style(cp, 0)
	f.Set(x, y, f.Glyph.CapL, cs)
	f.Text(x+1, y, c.Label, bs, w-2)
	f.Set(x+w-1, y, f.Glyph.CapR, cs)
}

func (t *Textarea) drawThumb(f *ui.Frame, rows int) {
	tr := t.text
	drawThumbAt(f, cell.Rect{X: tr.X + tr.W, Y: tr.Y, W: 1, H: tr.H}, t.top, rows)
}

func drawThumbAt(f *ui.Frame, tr cell.Rect, top, rows int) {
	h := tr.H
	size := max(h*h/rows, 1)
	pos := 0
	if rows > h {
		pos = top * (h - size) / (rows - h)
	}
	gl := f.Glyph.Thumb
	if gl == 0 || gl == '#' && f.Glyph == &ui.NerdGlyphs {
		gl = '▐'
	}
	st := f.Style(slotThumb, 0)
	x := tr.X
	for i := range size {
		f.Set(x, tr.Y+pos+i, gl, st)
	}
}
