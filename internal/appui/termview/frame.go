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
	// Below is the row under the last one while the view is scrolled back, so
	// that a painter can move the rows by less than one.
	Below Line
	// Cursor is nil when the cursor is hidden or the view is scrolled.
	Cursor *Cursor
	// Offset is how many rows the view sits above the live screen.
	Offset int
	// Images are the pictures on the view, the lowest first.
	Images []Image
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
	Fg, Bg color.Color
	Bold   bool
	Faint  bool
	Italic bool
	Strike bool
	// Underline is the shape of the line under the text, and UnderlineColor
	// its color, which is Fg when the program set none.
	Underline      uv.UnderlineStyle
	UnderlineColor color.Color
	// Link says that the program made the text a web link.
	Link bool
}

// Cursor is the cursor's cell and shape. Color is nil when the program set
// none.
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
	t.img.pieces = t.img.pieces[:0]
	if t.runCacheGen != t.gen {
		clear(t.runCache)
		t.runCacheGen = t.gen
	}
	dropped := t.emu.HistoryDropped()
	sbLen := int64(t.emu.ScrollbackLen())
	line := func(abs int64) Line {
		var runs []Run
		if cr, ok := t.runCache[abs]; ok && !cr.hasImg {
			runs = cr.runs
		} else {
			var hasImg bool
			runs, hasImg = t.rowRunsLocked(abs, dropped, sbLen, cols, rows, int(abs-top))
			if !hasImg {
				if t.runCache == nil {
					t.runCache = make(map[int64]cachedRow, rows+8)
				} else if len(t.runCache) > 512 {
					clear(t.runCache)
				}
				t.runCache[abs] = cachedRow{runs: runs}
			}
		}
		l := Line{Runs: runs}
		if t.selOn && abs >= from.Row && abs <= to.Row {
			a, b := 0, cols
			if abs == from.Row {
				a = from.Col
			}
			if abs == to.Row {
				b = to.Col + 1
			}
			l.SelFrom, l.SelTo = max(0, a), min(cols, b)
		}
		return l
	}
	for y := range rows {
		f.Lines[y] = line(top + int64(y))
	}
	if t.offset > 0 {
		f.Below = line(top + int64(rows))
	}
	f.Images = t.framePictures(rows)
	if t.offset == 0 && !t.emu.IsCursorHidden() {
		cp := t.emu.CursorPosition()
		if cp.X >= 0 && cp.X < cols && cp.Y >= 0 && cp.Y < rows {
			shape, _ := t.emu.CursorStyle()
			f.Cursor = &Cursor{X: cp.X, Y: cp.Y, Shape: shape, Color: t.emu.GuestCursorColor()}
		}
	}
	return f
}

func (t *Term) rowRunsLocked(abs, dropped, sbLen int64, cols, rows, y int) ([]Run, bool) {
	var sbLine uv.Line
	liveY := -1
	switch {
	case abs < dropped:
		return nil, false
	case abs < dropped+sbLen:
		sbLine = t.emu.ScrollbackLine(int(abs - dropped))
	default:
		liveY = int(abs - dropped - sbLen)
		if liveY >= rows {
			return nil, false
		}
	}
	var runs []Run
	var text strings.Builder
	var cur uv.Style
	link := ""
	start, cells := 0, 0
	hasImg := false
	flush := func() {
		if cells == 0 {
			return
		}
		runs = append(runs, t.styled(cur, Run{Col: start, Cells: cells, Text: text.String(), Link: link != "" && isWebLink(link)}))
		text.Reset()
		cells = 0
	}
	for x := 0; x < cols; x++ {
		var c *uv.Cell
		if liveY >= 0 {
			c = t.emu.CellAt(x, liveY)
		} else if x < len(sbLine) {
			c = &sbLine[x]
		}
		if c != nil && c.Width == 0 && c.Content == "" && x > 0 {
			continue
		}
		style := uv.Style{}
		content, to := " ", ""
		width := 1
		if c != nil {
			style, to = c.Style, c.Link.URL
			if c.Content != "" {
				content = c.Content
			}
			if c.Width > 1 {
				width = c.Width
			}
			if imageCell(content) {
				hasImg = true
				t.notePiece(c, x, y)
				content, width, style = " ", 1, uv.Style{Bg: c.Style.Bg}
			}
		}
		alone := len(content) != 1 || content[0] >= 0x80
		if cells > 0 && (alone || to != link || !cur.Equal(&style)) {
			flush()
		}
		if cells == 0 {
			cur, link, start = style, to, x
		}
		text.WriteString(content)
		cells += width
		x += width - 1
		if alone {
			flush()
		}
	}
	flush()
	return runs, hasImg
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
	r.Underline = s.Underline
	if s.Underline != uv.UnderlineNone {
		r.UnderlineColor = t.pal.resolve(s.UnderlineColor, fg)
	}
	if s.Attrs&uv.AttrConceal != 0 {
		r.Text, r.Underline, r.Strike = strings.Repeat(" ", r.Cells), uv.UnderlineNone, false
	}
	return r
}
