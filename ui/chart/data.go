package chart

import (
	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

// Tile is a stat tile: a label, a unit and a change on the first row, and
// the value in big pixel digits under them.
type Tile struct {
	Label, Unit string
	Value       string
	Delta       string  // the change, such as "9.7%"; empty for none
	Up          bool    // the change is a rise
	Tone        ui.Tone // the tone of the change
}

// TileHeight is the height of a tile that shows its value in big digits.
const TileHeight = 7

// Draw draws the tile as a card that fills r. The value is in big pixel
// digits when r is TileHeight rows tall and wide enough, else in bold text.
func (t Tile) Draw(f *ui.Frame, r cell.Rect) {
	if r.Empty() {
		return
	}
	prev := kit.Card(f, r, token.Surface)
	defer f.Restore(prev)
	x, w := r.X+2, max(r.W-4, 0)
	right := x + w
	if t.Delta != "" {
		mark := "▼ "
		if t.Up {
			mark = "▲ "
		}
		if f.Glyph == &ui.ASCIIGlyphs {
			mark = "-"
			if t.Up {
				mark = "+"
			}
		}
		st := f.Style(ui.TextTone.Tone(t.Tone), 0)
		dw := ui.Width(t.Delta)
		right -= dw
		f.Text(right, r.Y+1, t.Delta, st, dw)
		right -= ui.Width(mark)
		f.Text(right, r.Y+1, mark, st, ui.Width(mark))
		right--
	}
	lx := x + f.Text(x, r.Y+1, t.Label, f.Style(ui.TextMuted, 0), max(right-x, 0))
	if t.Unit != "" && lx+1+ui.Width(t.Unit) <= right {
		f.Text(lx+1, r.Y+1, t.Unit, f.Style(ui.TextFaint, 0), right-lx-1)
	}
	s := stylerOf(f)
	d := plot.Digits{Text: t.Value}
	m := Mode(f)
	if r.H >= TileHeight && d.Width(m) <= w {
		s.grid = d.DrawTo(s.grid, m)
		s.grid.Paint(f.Buf, x, r.Y+r.H-1-d.Rows(), s)
		return
	}
	if r.H >= 3 {
		bold := f.Buf.Tab.StyleOf(f.Style(ui.TextStrong, 0))
		bold.Attrs |= cell.Bold
		f.Text(x, r.Y+2, t.Value, f.Buf.Tab.Style(bold), w)
	}
}

// ReadoutRow is one row of a hover readout: a dot in Role, a label, and a
// value at the right. A row with no role has no dot.
type ReadoutRow struct {
	Role         plot.Role
	Label, Value string
	Bold         bool
}

// ReadoutSize is the size of the card Readout draws.
func ReadoutSize(title string, rows []ReadoutRow) (w, h int) {
	lw, vw := 0, 0
	for _, r := range rows {
		lw, vw = max(lw, ui.Width(r.Label)), max(vw, ui.Width(r.Value))
	}
	return 4 + max(ui.Width(title), 2+lw+3+vw), 1 + len(rows)
}

// Readout draws a hover readout as an overlay card in r: the title, then
// one row per item. Place r with ReadoutSize.
func Readout(f *ui.Frame, r cell.Rect, title string, rows []ReadoutRow) {
	if r.Empty() {
		return
	}
	prev := kit.Card(f, r, token.Overlay)
	defer f.Restore(prev)
	x, right := r.X+2, r.X+r.W-2
	f.Text(x, r.Y, title, f.Style(ui.TextMuted, 0), right-x)
	s := stylerOf(f)
	for i, row := range rows {
		y := r.Y + 1 + i
		if y >= r.Y+r.H {
			break
		}
		if row.Role != plot.None {
			s.grid = s.grid.Reset(1, 1)
			dot := "●"
			if f.Glyph == &ui.ASCIIGlyphs {
				dot = "*"
			}
			s.grid.Text(0, 0, dot, row.Role, false)
			s.grid.Paint(f.Buf, x, y, s)
		}
		vst := f.Style(ui.TextStrong, 0)
		if row.Bold {
			b := f.Buf.Tab.StyleOf(vst)
			b.Attrs |= cell.Bold
			vst = f.Buf.Tab.Style(b)
		}
		vw := ui.Width(row.Value)
		f.Text(right-vw, y, row.Value, vst, vw)
		f.Text(x+2, y, row.Label, f.Style(ui.TextMuted, 0), max(right-vw-1-x-2, 0))
	}
}
