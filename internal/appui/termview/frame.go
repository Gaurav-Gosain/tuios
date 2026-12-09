package termview

import (
	"image/color"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

// Frame is what a view paints: the visible rows as runs of one style, the
// cursor and where the selection is.
type Frame struct {
	Cols, Rows int
	// Bg is the pane's default background, which a painter fills first.
	Bg    color.Color
	Lines []Line
	// Cursor is nil when the cursor is hidden or the view is scrolled.
	Cursor *Cursor
	// Offset is how many rows the view sits above the live screen.
	Offset int
}

// Line is one row of the frame.
type Line struct {
	Runs []Run
	// Selected is the column range [From, To) the selection covers on this
	// row, or From == To when none.
	SelFrom, SelTo int
}

// Run is cells of one style. Col is its first column and Cells how many
// columns it covers: a wide character covers two with one rune. A cell that
// holds anything but one ASCII character is a run of its own, so a painter
// can put it on its cell when the font's advance for it is not one cell, or
// draw a box or block character as a shape.
type Run struct {
	Col, Cells int
	Text       string
	// Fg is resolved through the palette. Bg is nil for the pane's default
	// background, which needs no fill of its own.
	Fg, Bg    color.Color
	Bold      bool
	Faint     bool
	Italic    bool
	Underline bool
	Strike    bool
}

// Cursor is the cursor's cell and shape.
type Cursor struct {
	X, Y  int
	Shape vt.CursorStyle
	Color color.Color
}

// Frame returns the view as it is now.
func (t *Term) Frame() Frame {
	t.mu.Lock()
	defer t.mu.Unlock()
	cols, rows := t.emu.Width(), t.emu.Height()
	f := Frame{Cols: cols, Rows: rows, Bg: t.pal.Bg, Offset: t.offset, Lines: make([]Line, rows)}
	top := t.topLocked()
	from, to := t.sel.ordered()
	for y := range rows {
		abs := top + int64(y)
		f.Lines[y].Runs = t.runsLocked(t.lineLocked(abs), cols)
		if t.selOn && abs >= from.Row && abs <= to.Row {
			a, b := 0, cols
			if abs == from.Row {
				a = from.Col
			}
			if abs == to.Row {
				b = to.Col + 1
			}
			f.Lines[y].SelFrom, f.Lines[y].SelTo = max(0, a), min(cols, b)
		}
	}
	if t.offset == 0 && !t.emu.IsCursorHidden() {
		cp := t.emu.CursorPosition()
		if cp.X >= 0 && cp.X < cols && cp.Y >= 0 && cp.Y < rows {
			shape, _ := t.emu.CursorStyle()
			f.Cursor = &Cursor{X: cp.X, Y: cp.Y, Shape: shape, Color: t.pal.Cursor}
		}
	}
	return f
}

func (t *Term) runsLocked(line uv.Line, cols int) []Run {
	var runs []Run
	var text strings.Builder
	var cur uv.Style
	start, cells := 0, 0
	flush := func() {
		if cells == 0 {
			return
		}
		runs = append(runs, t.styled(cur, Run{Col: start, Cells: cells, Text: text.String()}))
		text.Reset()
		cells = 0
	}
	for x := 0; x < cols; x++ {
		var c *uv.Cell
		if x < len(line) {
			c = &line[x]
		}
		if c != nil && c.Width == 0 && c.Content == "" && x > 0 {
			continue
		}
		style := uv.Style{}
		content := " "
		width := 1
		if c != nil {
			style = c.Style
			if c.Content != "" {
				content = c.Content
			}
			if c.Width > 1 {
				width = c.Width
			}
		}
		alone := len(content) != 1 || content[0] >= 0x80
		if cells > 0 && (alone || !cur.Equal(&style)) {
			flush()
		}
		if cells == 0 {
			cur, start = style, x
		}
		text.WriteString(content)
		cells += width
		x += width - 1
		if alone {
			flush()
		}
	}
	flush()
	return runs
}

func (t *Term) styled(s uv.Style, r Run) Run {
	fg := t.pal.resolve(s.Fg, t.pal.Fg)
	bg := t.pal.resolve(s.Bg, nil)
	if s.Attrs&uv.AttrReverse != 0 {
		if bg == nil {
			bg = t.pal.Bg
		}
		fg, bg = bg, fg
	}
	r.Fg, r.Bg = fg, bg
	r.Bold = s.Attrs&uv.AttrBold != 0
	r.Faint = s.Attrs&uv.AttrFaint != 0
	r.Italic = s.Attrs&uv.AttrItalic != 0
	r.Strike = s.Attrs&uv.AttrStrikethrough != 0
	r.Underline = s.Underline != uv.UnderlineNone
	return r
}

// Fit is the size in cells that a view of w by h fits with cells of cellW
// by cellH, at least one by one.
func Fit(w, h, cellW, cellH float32) (cols, rows int) {
	if cellW <= 0 || cellH <= 0 {
		return 1, 1
	}
	return max(1, int(w/cellW)), max(1, int(h/cellH))
}
