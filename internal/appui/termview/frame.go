package termview

import (
	"image/color"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	kcell "tuios.dev/cell"
	"tuios.dev/vt"
)

var (
	kColorANSI  = uint32(kcell.ANSI(0) >> 24)
	kColorIndex = uint32(kcell.Index(0) >> 24)
	kColorRGB   = uint32(kcell.RGB(0, 0, 0) >> 24)
	blankRowStr = strings.Repeat(" ", 256)
)

func blankSpaces(n int) string {
	if n <= len(blankRowStr) {
		return blankRowStr[:n]
	}
	return strings.Repeat(" ", n)
}

func kcellColor(c kcell.Color) color.Color {
	if c.IsDefault() {
		return nil
	}
	switch uint32(c >> 24) {
	case kColorANSI:
		return ansi.BasicColor(c & 0xff)
	case kColorIndex:
		return ansi.IndexedColor(c & 0xff)
	case kColorRGB:
		return color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
	}
	return nil
}

func kcellStyle(st kcell.Style) uv.Style {
	var out uv.Style
	out.Fg = kcellColor(st.Fg)
	out.Bg = kcellColor(st.Bg)
	out.UnderlineColor = kcellColor(st.Ul)
	if st.Attrs&kcell.Bold != 0 {
		out.Attrs |= uv.AttrBold
	}
	if st.Attrs&kcell.Faint != 0 {
		out.Attrs |= uv.AttrFaint
	}
	if st.Attrs&kcell.Italic != 0 {
		out.Attrs |= uv.AttrItalic
	}
	if st.Attrs&kcell.Reverse != 0 {
		out.Attrs |= uv.AttrReverse
	}
	if st.Attrs&kcell.Conceal != 0 {
		out.Attrs |= uv.AttrConceal
	}
	if st.Attrs&kcell.Strikethrough != 0 {
		out.Attrs |= uv.AttrStrikethrough
	}
	switch st.Underline {
	case kcell.SingleUnderline:
		out.Underline = uv.UnderlineSingle
	case kcell.DoubleUnderline:
		out.Underline = uv.UnderlineDouble
	case kcell.CurlyUnderline:
		out.Underline = uv.UnderlineCurly
	case kcell.DottedUnderline:
		out.Underline = uv.UnderlineDotted
	case kcell.DashedUnderline:
		out.Underline = uv.UnderlineDashed
	}
	return out
}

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
	Underline      uv.Underline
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
				maxCached := max(rows*2, 128)
				if t.runCache == nil {
					t.runCache = make(map[int64]cachedRow, rows+8)
				} else if len(t.runCache) > maxCached {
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
	switch {
	case abs < dropped:
		return nil, false
	case abs < dropped+sbLen:
		return t.uvLineRunsLocked(t.emu.ScrollbackLine(int(abs-dropped)), cols, y)
	default:
		liveY := int(abs - dropped - sbLen)
		if liveY >= rows {
			return nil, false
		}
		return t.liveRowRunsLocked(liveY, cols, y)
	}
}

func (t *Term) liveRowRunsLocked(liveY, cols, y int) ([]Run, bool) {
	if t.cellTab == nil {
		t.cellTab = kcell.NewTable()
	} else if t.cellTab.Full() {
		t.cellTab.Reset()
		t.rowMap = vt.RowMap{}
	}
	if len(t.rowBuf) < cols {
		t.rowBuf = make([]kcell.Cell, cols)
	}
	row := t.rowBuf[:cols]
	if !t.emu.RowInto(row, liveY, t.cellTab, &t.rowMap) {
		return []Run{{Col: 0, Cells: cols, Text: blankSpaces(cols), Fg: t.pal.Fg}}, false
	}
	count := 1
	for x := 1; x < cols; x++ {
		if row[x].Style != row[x-1].Style {
			count++
		}
	}
	runs := make([]Run, 0, count)
	var text strings.Builder
	text.Grow(cols)
	from := 0
	var curID uint16
	var cur uv.Style
	link := ""
	start, cells := 0, 0
	hasImg := false
	flush := func() {
		if cells == 0 {
			return
		}
		runs = append(runs, t.pal.styled(cur, Run{Col: start, Cells: cells, Text: text.String()[from:], Link: link != "" && isWebLink(link)}))
		from = text.Len()
		cells = 0
	}
	for x := 0; x < cols; x++ {
		c := row[x]
		if c.Continuation() && x > 0 {
			continue
		}
		width := int(c.Width)
		if width < 1 {
			width = 1
		}
		if c.Flags == 0 && c.Rune < 0x80 && width == 1 {
			ch := byte(c.Rune)
			if ch == 0 {
				ch = ' '
			}
			if cells == 0 {
				curID = c.Style
				st := t.cellTab.StyleOf(curID)
				cur = kcellStyle(st)
				if st.Link != 0 {
					link = t.cellTab.LinkOf(st.Link).URI
				} else {
					link = ""
				}
				start = x
			} else if c.Style != curID {
				flush()
				curID = c.Style
				st := t.cellTab.StyleOf(curID)
				cur = kcellStyle(st)
				if st.Link != 0 {
					link = t.cellTab.LinkOf(st.Link).URI
				} else {
					link = ""
				}
				start = x
			}
			text.WriteByte(ch)
			cells++
			continue
		}
		st := t.cellTab.StyleOf(c.Style)
		style := kcellStyle(st)
		to := ""
		if st.Link != 0 {
			to = t.cellTab.LinkOf(st.Link).URI
		}
		content := t.cellTab.Text(c)
		if content == "" {
			content = " "
		}
		if c.Flags&kcell.FlagPlaceholder != 0 || imageCell(content) {
			hasImg = true
			uc := uv.Cell{Content: content, Width: width, Style: style}
			t.notePiece(&uc, x, y)
			content, width, style = " ", 1, uv.Style{Bg: style.Bg}
		}
		alone := len(content) != 1 || content[0] >= 0x80
		if cells > 0 && (alone || to != link || !cur.Equal(&style)) {
			flush()
		}
		if cells == 0 {
			curID, cur, link, start = c.Style, style, to, x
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

func (t *Term) uvLineRunsLocked(sbLine uv.Line, cols, y int) ([]Run, bool) {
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
		runs = append(runs, t.pal.styled(cur, Run{Col: start, Cells: cells, Text: text.String(), Link: link != "" && isWebLink(link)}))
		text.Reset()
		cells = 0
	}
	for x := 0; x < cols; x++ {
		var c *uv.Cell
		if x < len(sbLine) {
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

func (p *Palette) styled(s uv.Style, r Run) Run {
	fg := p.resolve(s.Fg, p.Fg)
	bg := p.resolve(s.Bg, nil)
	if s.Attrs&uv.AttrReverse != 0 {
		if bg == nil {
			bg = p.Bg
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
		r.UnderlineColor = p.resolve(s.UnderlineColor, fg)
	}
	if s.Attrs&uv.AttrConceal != 0 {
		r.Text, r.Underline, r.Strike = strings.Repeat(" ", r.Cells), uv.UnderlineNone, false
	}
	return r
}

// CaptureLines reads colors and text from capture-pane output. It ignores other terminal commands.
func (p *Palette) CaptureLines(content string) []Line {
	parser := ansi.GetParser()
	defer ansi.PutParser(parser)
	var style uv.Style
	var state byte
	var text strings.Builder
	var cells, col int
	lines := []Line{{}}
	flush := func() {
		if text.Len() == 0 {
			return
		}
		line := &lines[len(lines)-1]
		line.Runs = append(line.Runs, p.styled(style, Run{Col: col, Cells: cells, Text: text.String()}))
		col += cells
		cells = 0
		text.Reset()
	}
	for len(content) > 0 {
		seq, width, n, next := ansi.DecodeSequence(content, state, parser)
		content, state = content[n:], next
		switch {
		case seq == "\n":
			flush()
			lines = append(lines, Line{})
			col = 0
		case ansi.HasCsiPrefix(seq) && parser.Command() == 'm':
			flush()
			uv.ReadStyle(parser.Params(), &style)
		case width > 0 || len(seq) > 1 && seq[0] >= 0xc2:
			text.WriteString(seq)
			cells += width
		}
	}
	flush()
	return lines
}
