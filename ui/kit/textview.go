package kit

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

// TextView is read-only text the person can select and copy: a log, a code
// block, the body of a dialog. It wraps at the width Draw gets and scrolls
// with the wheel when the text is taller than its rect, with a thin thumb.
//
// The mouse selects as in a text field. A press places the start, a drag
// selects, and a drag past the top or the bottom scrolls one row for each
// motion event. A double click selects a word and a triple click a line.
// A drag after them grows the selection by words or lines. Shift+click
// extends the selection. With focus, shift and the arrow keys select,
// ctrl+a selects all, ctrl+c copies, and esc drops the selection.
//
// The zero value is empty. Set the text with SetValue.
type TextView struct {
	behavior.TextEdit
	// ID names the hit region. Zero adds no region.
	ID hit.ID
	// Slot is the style of the text. Zero is ui.TextInk.
	Slot ui.Slot

	rect  cell.Rect
	text  cell.Rect
	top   int
	press behavior.Drag
	thumb bool
}

// NewTextView is a TextView that holds s, with the WordSpace rule.
func NewTextView(s string) *TextView {
	v := &TextView{}
	v.Words = behavior.WordSpace
	v.SetValue(s)
	return v
}

// Rows is the height the text wants at width w.
func (v *TextView) Rows(w int) int {
	v.ReadOnly = true
	v.SetWidth(max(w, 1))
	return len(v.TextEdit.Rows())
}

// Top is the first row Draw shows.
func (v *TextView) Top() int { return v.top }

// Update handles one event: a mouse event on the text, or a key while the
// view has focus. It returns Copy with the text for ctrl+c, Handled for a
// selection or a scroll, and None for an event the view does not use. A
// press outside the view drops the selection and returns None.
func (v *TextView) Update(ev ui.Event) ui.Action {
	v.ReadOnly = true
	switch ev.Kind {
	case ui.MouseEvent:
		return v.mouse(ev.Mouse)
	case ui.KeyEvent:
	default:
		return ui.Action{}
	}
	if ev.Key == "esc" || ev.Key == "escape" {
		if _, _, sel := v.Selection(); sel {
			v.SetCaret(v.Caret())
			return ui.Action{Kind: ui.Handled}
		}
		return ui.Action{}
	}
	r := v.Key(ev.Key, ev.Text)
	switch {
	case r.Intent == behavior.IntentCopy:
		return ui.Action{Kind: ui.Copy, Text: v.Clip()}
	case r.Intent != behavior.IntentNone:
		return ui.Action{Kind: ui.Handled}
	case r.Handled:
		v.follow()
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (v *TextView) mouse(m ui.Mouse) ui.Action {
	r := v.text
	inside := m.X >= r.X && m.X < v.rect.X+v.rect.W && m.Y >= r.Y && m.Y < r.Y+r.H
	switch {
	case m.Action == ui.Wheel && inside:
		rows := len(v.TextEdit.Rows())
		switch m.Button {
		case ui.WheelUp:
			v.top = max(v.top-3, 0)
		case ui.WheelDown:
			v.top = min(v.top+3, max(rows-r.H, 0))
		default:
			return ui.Action{}
		}
		return ui.Action{Kind: ui.Handled}
	case m.Action == ui.Press && m.Button == ui.Left && inside:
		v.press.Press(m.X, m.Y)
		v.Click(m.Y-r.Y+v.top, m.X-r.X, m.Count, m.Mod&ui.Shift != 0)
		return ui.Action{Kind: ui.Handled}
	case m.Action == ui.Press && !inside:
		if _, _, sel := v.Selection(); sel {
			v.SetCaret(v.Caret())
		}
		return ui.Action{}
	case m.Action == ui.Motion && v.press.Held:
		if !v.press.Move(m.X, m.Y) {
			return ui.Action{Kind: ui.Handled}
		}
		rows := len(v.TextEdit.Rows())
		switch behavior.Edge(m.Y, r.Y, r.Y+r.H) {
		case -1:
			v.top = max(v.top-1, 0)
		case 1:
			v.top = min(v.top+1, max(rows-r.H, 0))
		}
		v.Drag(min(max(m.Y-r.Y, 0), r.H-1)+v.top, m.X-r.X)
		return ui.Action{Kind: ui.Handled}
	case m.Action == ui.Release && v.press.Release():
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (v *TextView) follow() {
	row, _ := v.CaretRow()
	h := max(v.text.H, 1)
	switch {
	case row < v.top:
		v.top = row
	case row >= v.top+h:
		v.top = row - h + 1
	}
}

// Draw draws the text in r, on the context ground. st adds Focused; focus
// also comes from the frame (Frame.Focused of ID).
func (v *TextView) Draw(f *ui.Frame, r cell.Rect, st token.State) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	v.ReadOnly = true
	v.rect = r
	if v.ID != 0 {
		if f.Focused(v.ID) {
			st |= token.Focused
		}
		f.Region(hit.Region{Rect: r, ID: v.ID, Kind: hit.Text, Cursor: hit.CursorText, Focusable: true})
	}
	v.SetWidth(r.W)
	rows := v.TextEdit.Rows()
	v.thumb = len(rows) > r.H && r.W > 1
	tw := r.W
	if v.thumb {
		tw--
		v.SetWidth(tw)
		rows = v.TextEdit.Rows()
	}
	v.text = cell.Rect{X: r.X, Y: r.Y, W: tw, H: r.H}
	v.top = min(v.top, max(len(rows)-r.H, 0))
	slot := v.Slot
	if slot == 0 {
		slot = ui.TextInk
	}
	text := f.Style(slot, 0)
	selSt := f.Style(ui.TextSelection, token.Selected|st&token.Focused)
	gs := v.Glyphs()
	lo, hi, sel := v.Selection()
	for vr := 0; vr < r.H && v.top+vr < len(rows); vr++ {
		row := rows[v.top+vr]
		y := r.Y + vr
		col := 0
		run, runX, runW := -1, 0, 0
		var runSt uint16
		for i := row.Start; i < row.End; i++ {
			g := gs[i]
			x := r.X + col
			w := min(int(g.W), tw)
			if x+w > r.X+tw {
				break
			}
			col += int(g.W)
			on := int(g.Off)
			gst := text
			if sel && on >= lo && on < hi {
				gst = selSt
			}
			plain := g.Kind != behavior.GlyphTab && g.Kind != behavior.GlyphChip
			if run >= 0 && (!plain || gst != runSt) {
				f.Text(runX, y, v.Clusters(run, i), runSt, runW)
				run = -1
			}
			switch {
			case plain && run < 0:
				run, runX, runW, runSt = i, x, w, gst
			case plain:
				runW += w
			default:
				f.Fill(cell.Rect{X: x, Y: y, W: w, H: 1}, gst)
			}
		}
		if run >= 0 {
			f.Text(runX, y, v.Clusters(run, row.End), runSt, runW)
		}
		if sel && row.End < len(gs) && gs[row.End].Kind == behavior.GlyphNewline {
			if on := int(gs[row.End].Off); on >= lo && on < hi && col < tw {
				f.Set(r.X+col, y, ' ', selSt)
			}
		}
	}
	if v.thumb {
		drawThumbAt(f, cell.Rect{X: r.X + tw, Y: r.Y, W: 1, H: r.H}, v.top, len(rows))
	}
}
