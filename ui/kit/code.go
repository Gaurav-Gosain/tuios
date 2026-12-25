package kit

import (
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/glint"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

var (
	slotCode         = ui.DefineSlot("code", ui.Spec{Fg: ui.Ink, Bg: ui.Down})
	slotCodeHead     = ui.DefineSlot("code.head", ui.Spec{Fg: ui.Muted, Bg: ui.Down})
	slotCodeGutter   = ui.DefineSlot("code.gutter", ui.Spec{Fg: ui.Faint, Bg: ui.Down})
	slotCodeKeyword  = ui.DefineSlot("code.keyword", ui.Spec{Fg: ui.Text, Bg: ui.Down, Tone: ui.Accent})
	slotCodeType     = ui.DefineSlot("code.type", ui.Spec{Fg: ui.Text, Bg: ui.Down, Tone: ui.Info})
	slotCodeFunc     = ui.DefineSlot("code.function", ui.Spec{Fg: ui.Text, Bg: ui.Down, Tone: ui.Info})
	slotCodeString   = ui.DefineSlot("code.string", ui.Spec{Fg: ui.Text, Bg: ui.Down, Tone: ui.Success})
	slotCodeNumber   = ui.DefineSlot("code.number", ui.Spec{Fg: ui.Text, Bg: ui.Down, Tone: ui.Warning})
	slotCodeComment  = ui.DefineSlot("code.comment", ui.Spec{Fg: ui.Faint, Bg: ui.Down, Attrs: cell.Italic})
	slotCodeOperator = ui.DefineSlot("code.operator", ui.Spec{Fg: ui.Muted, Bg: ui.Down})
	slotCodeError    = ui.DefineSlot("code.error", ui.Spec{Fg: ui.Text, Bg: ui.Down, Tone: ui.Danger})
	slotCodeInserted = ui.DefineSlot("code.inserted", ui.Spec{Fg: ui.Text, Bg: ui.Down, Tone: ui.Success})
	slotCodeStrong   = ui.DefineSlot("code.strong", ui.Spec{Fg: ui.Ink, Bg: ui.Down, Attrs: cell.Bold})
	slotCodeMark     = ui.DefineSlot("code.mark", ui.Spec{Fg: ui.Faint, Bg: ui.Down})
	slotCodeChip     = ui.DefineSlot("code.chip", ui.Spec{Fg: ui.Muted, Bg: ui.Down})
	slotCodeChipHot  = ui.DefineSlot("code.chip.hover", ui.Spec{Fg: ui.Ink, Bg: ui.Step})
	slotCodeChipOn   = ui.DefineSlot("code.chip.on", ui.Spec{Fg: ui.Text, Bg: ui.Down, Tone: ui.Accent})
)

func codeSlot(c glint.Class) ui.Slot {
	switch c {
	case glint.KeywordType, glint.NameClass, glint.NameBuiltin, glint.NameNamespace:
		return slotCodeType
	case glint.NameFunction, glint.NameFunctionMagic, glint.NameDecorator, glint.NameTag:
		return slotCodeFunc
	case glint.KeywordConstant, glint.NameConstant, glint.NameBuiltinPseudo, glint.LiteralDate:
		return slotCodeNumber
	case glint.NameAttribute, glint.NameProperty, glint.NameLabel:
		return slotCodeType
	case glint.GenericDeleted, glint.GenericError, glint.GenericTraceback, glint.Error:
		return slotCodeError
	case glint.GenericInserted:
		return slotCodeInserted
	case glint.GenericHeading, glint.GenericSubheading, glint.GenericStrong:
		return slotCodeStrong
	}
	switch c.Category() {
	case glint.Keyword:
		return slotCodeKeyword
	case glint.String:
		return slotCodeString
	case glint.Number, glint.Literal:
		return slotCodeNumber
	case glint.Comment:
		return slotCodeComment
	case glint.Operator, glint.Punctuation:
		return slotCodeOperator
	}
	return slotCode
}

const codeTab = 4

type codeRow struct {
	line       int
	start, end int
}

// Code is a block of source code, highlighted by glint, with line numbers,
// a copy button and soft wrap. It scrolls up and down, and left and right
// when wrap is off.
//
// Keys: c copies, w turns wrap on and off, arrows and page keys scroll.
// A click on the copy button copies. Update returns Copy with the source.
//
// The mouse selects as in a TextView. A drag selects, a double click selects
// a word and a triple click a line, and a drag after them grows by words or
// lines. A drag past the top or the bottom scrolls. Shift+click extends the
// selection. With focus, ctrl+c copies the selection, ctrl+a selects all
// and esc drops the selection.
type Code struct {
	ID   hit.ID
	Name string
	// Source is the code. Lang is its language, as a Markdown fence names
	// it. With no Lang the language comes from File and the first line.
	Source string
	Lang   string
	File   string
	// LineNumbers draws a gutter of line numbers. Wrap folds long lines.
	LineNumbers bool
	Wrap        bool
	// NoHeader leaves out the row with the language and the buttons.
	NoHeader bool
	Focused  bool

	scroll  Scroll
	left    int
	maxW    int
	src     string
	lang    glint.Lang
	langIn  string
	fileIn  string
	lines   []string
	lineW   []int
	toks    [][]glint.Token
	rows    []codeRow
	rowsW   int
	rowsSet bool
	copyAt  cell.Rect
	wrapAt  cell.Rect
	copied  time.Time
	now     time.Time
	view    cell.Rect
	first   int
	tx      int
	starts  []int
	text    string
	anchor  int
	caret   int
	unit    int
	u0, u1  int
	press   behavior.Drag
}

// Language is the name of the language the block is highlighted as, or ""
// for plain text.
func (c *Code) Language() string {
	c.prepare()
	if c.lang == 0 {
		return ""
	}
	return c.lang.Name()
}

func (c *Code) prepare() {
	if c.lines != nil && c.src == c.Source && c.langIn == c.Lang && c.fileIn == c.File {
		return
	}
	c.src, c.langIn, c.fileIn = c.Source, c.Lang, c.File
	text := strings.TrimRight(strings.ReplaceAll(c.Source, "\r\n", "\n"), "\n")
	c.lines = strings.Split(text, "\n")
	c.maxW = 0
	if cap(c.lineW) < len(c.lines) {
		c.lineW = make([]int, len(c.lines))
	} else {
		c.lineW = c.lineW[:len(c.lines)]
	}
	for i, l := range c.lines {
		if strings.IndexByte(l, '\t') >= 0 {
			l = expandTab(l)
			c.lines[i] = l
		}
		lw := ui.Width(l)
		c.lineW[i] = lw
		c.maxW = max(c.maxW, lw)
	}
	first := ""
	if len(c.lines) > 0 {
		first = c.lines[0]
	}
	c.lang = glint.ByName(c.Lang)
	if c.lang == 0 {
		c.lang = glint.Detect(c.File, first)
	}
	c.starts = c.starts[:0]
	at := 0
	for _, l := range c.lines {
		c.starts = append(c.starts, at)
		at += len(l) + 1
	}
	c.text = strings.Join(c.lines, "\n")
	c.anchor, c.caret = 0, 0
	c.toks = c.toks[:0]
	var st glint.State
	for _, l := range c.lines {
		var toks []glint.Token
		st, toks = c.lang.Line(st, l, nil)
		c.toks = append(c.toks, toks)
	}
	c.rowsSet = false
}

func expandTab(s string) string {
	var b strings.Builder
	col := 0
	for i, seg := range strings.Split(s, "\t") {
		if i > 0 {
			n := codeTab - col%codeTab
			b.WriteString(strings.Repeat(" ", n))
			col += n
		}
		b.WriteString(seg)
		col += ui.Width(seg)
	}
	return b.String()
}

func (c *Code) gutter() int {
	if !c.LineNumbers {
		return 0
	}
	n, d := len(c.lines), 1
	for n >= 10 {
		n /= 10
		d++
	}
	return d + 2
}

func (c *Code) header() int {
	if c.NoHeader {
		return 0
	}
	return 1
}

func (c *Code) layout(w int) {
	if c.rowsSet && c.rowsW == w {
		return
	}
	c.rowsSet, c.rowsW = true, w
	c.rows = c.rows[:0]
	for i, l := range c.lines {
		if !c.Wrap || w <= 0 {
			c.rows = append(c.rows, codeRow{line: i, end: len(l)})
			continue
		}
		start, col := 0, 0
		at := 0
		for g, gw := range cellstr.Graphemes(l) {
			if col+gw > w && at > start {
				c.rows = append(c.rows, codeRow{line: i, start: start, end: at})
				start, col = at, 0
			}
			col += gw
			at += len(g)
		}
		c.rows = append(c.rows, codeRow{line: i, start: start, end: len(l)})
	}
}

// Height is the rows the block takes at width w with nothing cut.
func (c *Code) Height(w int) int {
	c.prepare()
	c.layout(max(1, w-2-c.gutter()))
	return len(c.rows) + c.header()
}

// Size is the cells the block takes inside at most w by h cells.
func (c *Code) Size(f *ui.Frame, w, h int) (cw, ch int) {
	c.prepare()
	cw = min(w, c.maxW+2+c.gutter())
	cw = max(cw, min(w, 16))
	return cw, min(h, c.Height(cw))
}

// Draw draws the block in r.
func (c *Code) Draw(f *ui.Frame, r cell.Rect) {
	if r.Empty() {
		return
	}
	if r.Intersect(f.ClipRect()).Empty() {
		f.FillSlot(r, slotCode, 0)
		return
	}
	c.prepare()
	c.now = f.Now
	f.FillSlot(r, slotCode, 0)
	if c.ID != 0 {
		f.Region(hit.Region{ID: c.ID, Rect: r, Kind: hit.Area, Focusable: true})
	}
	body := r
	if c.header() > 0 && r.H > 1 {
		c.drawHeader(f, cell.Rect{X: r.X, Y: r.Y, W: r.W, H: 1})
		body.Y++
		body.H--
	}
	gw := c.gutter()
	text := max(1, body.W-2-gw)
	c.layout(text)
	c.scroll.ID = c.ID.Sub(3)
	c.scroll.Content = len(c.rows)
	c.scroll.Draw(f, body, func(f *ui.Frame, v cell.Rect, first int) {
		c.view, c.first = v, first
		c.drawRows(f, v, first, gw)
	})
	if c.Focused && c.header() > 0 {
		st := f.Style(slotImageRing, 0)
		f.Set(r.X, r.Y, f.Glyph.Frame[0], st)
		f.Set(r.X+r.W-1, r.Y, f.Glyph.Frame[1], st)
	}
	c.report(f, r)
}

func (c *Code) drawHeader(f *ui.Frame, r cell.Rect) {
	f.FillSlot(r, slotCodeHead, 0)
	label := c.Language()
	if c.File != "" {
		label = c.File
	}
	x := r.X + r.W - 1
	copyLabel := "copy"
	if !c.copied.IsZero() && f.Now.Sub(c.copied) < 1500*time.Millisecond {
		copyLabel = "copied"
		f.Wake(c.copied.Add(1500 * time.Millisecond))
	}
	c.copyAt, x = c.chip(f, x, r.Y, copyLabel, c.ID.Sub(1), false)
	c.wrapAt, x = c.chip(f, x-1, r.Y, "wrap", c.ID.Sub(2), c.Wrap)
	f.TextCut(r.X+1, r.Y, label, f.Style(slotCodeHead, 0), max(0, x-r.X-2))
}

func (c *Code) chip(f *ui.Frame, end, y int, label string, id hit.ID, on bool) (cell.Rect, int) {
	w := ui.Width(label) + 2
	r := cell.Rect{X: end - w, Y: y, W: w, H: 1}
	s := slotCodeChip
	switch {
	case f.Hovered(id):
		s = slotCodeChipHot
	case on:
		s = slotCodeChipOn
	}
	st := f.Style(s, 0)
	f.Fill(r, st)
	f.Text(r.X+1, y, label, st, w-2)
	if c.ID != 0 {
		f.Region(hit.Region{ID: id, Rect: r, Kind: hit.Button, Cursor: hit.CursorPointer})
	}
	return r, r.X
}

func (c *Code) drawRows(f *ui.Frame, v cell.Rect, first, gw int) {
	gst := f.Style(slotCodeGutter, 0)
	mst := f.Style(slotCodeMark, 0)
	tx := v.X + 1 + gw
	c.tx = tx
	tw := max(0, v.X+v.W-1-tx)
	lo, hi := c.Selection()
	sel := f.Style(ui.TextSelection, token.Selected|c.state())
	if !c.Wrap {
		c.left = min(c.left, max(0, c.maxW-tw))
	} else {
		c.left = 0
	}
	clip := f.ClipRect()
	for i := range v.H {
		ri := first + i
		if ri >= len(c.rows) {
			break
		}
		y := v.Y + i
		if y < clip.Y || y >= clip.Y+clip.H {
			continue
		}
		row := c.rows[ri]
		if gw > 0 && (row.start == 0) {
			n := itoa(row.line + 1)
			f.TextR(v.X+gw-1, y, n, gst)
		}
		c.drawLine(f, tx, y, tw, row, lo, hi, sel)
		lw := c.lineW[row.line]
		if !c.Wrap && lw-c.left > tw && tw > 0 {
			f.Set(tx+tw, y, '›', mst)
		}
		if !c.Wrap && c.left > 0 && lw > 0 {
			f.Set(tx-1, y, '‹', mst)
		}
	}
}

func (c *Code) drawLine(f *ui.Frame, x, y, w int, row codeRow, lo, hi int, sel uint16) {
	if w <= 0 {
		return
	}
	line := c.lines[row.line]
	toks := c.toks[row.line]
	base := c.starts[row.line]
	clip := f.ClipRect()
	clipEnd := clip.X + clip.W
	endX := min(x+w, clipEnd)
	unclippedRight := x+w <= clipEnd
	col := -c.left
	for start, t := range glint.Spans(toks) {
		end := t.End()
		if end <= row.start || start >= row.end {
			continue
		}
		s, e := max(start, row.start), min(end, row.end)
		st := f.Style(codeSlot(t.Class()), 0)
		at := base + s
		seg := line[s:e]
		if col >= 0 && (lo == hi || base+e <= lo || at >= hi) {
			if x+col+len(seg) <= endX {
				col += f.Text(x+col, y, seg, st, w-col)
				if col >= w {
					return
				}
				continue
			}
			if unclippedRight && cellstr.PrintableASCII(seg) == len(seg) {
				rem := w - col
				f.Text(x+col, y, seg[:rem], st, rem)
				return
			}
		}
		for g, gw := range cellstr.Graphemes(seg) {
			if col >= w {
				return
			}
			if col >= 0 && col+gw <= w {
				gst := st
				if at >= lo && at < hi {
					gst = sel
				}
				f.Text(x+col, y, g, gst, gw)
			}
			col += gw
			at += len(g)
		}
	}
	if row.end == len(line) && hi > base+len(line) && lo <= base+len(line) && col >= 0 && col < w {
		f.Set(x+col, y, ' ', sel)
	}
}

func (c *Code) state() token.State {
	if c.Focused {
		return token.Focused
	}
	return 0
}

// Selection is the selected byte range of the code, lo to hi, with tabs
// made spaces. It is empty when nothing is selected.
func (c *Code) Selection() (lo, hi int) {
	return min(c.anchor, c.caret), max(c.anchor, c.caret)
}

// Selected is the selected text.
func (c *Code) Selected() string {
	c.prepare()
	lo, hi := c.Selection()
	return c.text[min(lo, len(c.text)):min(hi, len(c.text))]
}

// Select selects the bytes lo to hi of the code.
func (c *Code) Select(lo, hi int) {
	c.prepare()
	c.anchor, c.caret = min(max(lo, 0), len(c.text)), min(max(hi, 0), len(c.text))
}

func (c *Code) offsetAt(x, y int) int {
	if len(c.rows) == 0 {
		return 0
	}
	ri := min(max(y-c.view.Y+c.first, 0), len(c.rows)-1)
	row := c.rows[ri]
	line := c.lines[row.line]
	want := x - c.tx + c.left
	col, at := 0, row.start
	for g, gw := range cellstr.Graphemes(line[row.start:row.end]) {
		if col+gw > want {
			if want-col >= (gw+1)/2 {
				at += len(g)
			}
			break
		}
		col += gw
		at += len(g)
	}
	if want < 0 {
		at = row.start
	}
	return c.starts[row.line] + at
}

func codeWord(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}

func (c *Code) span(p, unit int) (int, int) {
	switch unit {
	case 2:
		lo, hi := p, p
		for lo > 0 && codeWord(c.text[lo-1]) {
			lo--
		}
		for hi < len(c.text) && codeWord(c.text[hi]) {
			hi++
		}
		if lo == hi && hi < len(c.text) && c.text[hi] != '\n' {
			hi++
		}
		return lo, hi
	case 3:
		lo := strings.LastIndexByte(c.text[:p], '\n') + 1
		hi := len(c.text)
		if i := strings.IndexByte(c.text[p:], '\n'); i >= 0 {
			hi = p + i + 1
		}
		return lo, hi
	}
	return p, p
}

func (c *Code) extend(p int) {
	if c.unit <= 1 {
		c.caret = p
		return
	}
	lo, hi := c.span(p, c.unit)
	if lo < c.u0 {
		c.anchor, c.caret = c.u1, lo
	} else {
		c.anchor, c.caret = c.u0, max(hi, c.u1)
	}
}

func (c *Code) selectMouse(m ui.Mouse) (ui.Action, bool) {
	switch {
	case m.Action == ui.Press && m.Button == ui.Left && inside(c.view, m.X, m.Y):
		c.press.Press(m.X, m.Y)
		p := c.offsetAt(m.X, m.Y)
		if m.Mod&ui.Shift != 0 {
			c.unit = 1
			c.caret = p
			return ui.Action{Kind: ui.Handled}, true
		}
		c.unit = min(max(m.Count, 1), 3)
		c.u0, c.u1 = c.span(p, c.unit)
		c.anchor, c.caret = c.u0, c.u1
		return ui.Action{Kind: ui.Handled}, true
	case m.Action == ui.Press && !inside(c.view, m.X, m.Y):
		c.anchor = c.caret
	case m.Action == ui.Motion && c.press.Held:
		if !c.press.Move(m.X, m.Y) {
			return ui.Action{Kind: ui.Handled}, true
		}
		switch behavior.Edge(m.Y, c.view.Y, c.view.Y+c.view.H) {
		case -1:
			c.scroll.By(-1)
			c.first = max(c.first-1, 0)
		case 1:
			c.scroll.By(1)
			c.first = min(c.first+1, max(len(c.rows)-c.view.H, 0))
		}
		y := min(max(m.Y, c.view.Y), c.view.Y+c.view.H-1)
		c.extend(c.offsetAt(m.X, y))
		return ui.Action{Kind: ui.Handled}, true
	case m.Action == ui.Release && c.press.Release():
		return ui.Action{Kind: ui.Handled}, true
	}
	return ui.Action{}, false
}

var smallLineNums = func() [1024]string {
	var a [1024]string
	for i := range a {
		var b [20]byte
		j := len(b)
		n := i
		for {
			j--
			b[j] = byte('0' + n%10)
			n /= 10
			if n == 0 {
				break
			}
		}
		a[i] = string(b[j:])
	}
	return a
}()

func itoa(n int) string {
	if uint(n) < uint(len(smallLineNums)) {
		return smallLineNums[n]
	}
	var b [20]byte
	i := len(b)
	for {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
		if n == 0 {
			break
		}
	}
	return string(b[i:])
}

func (c *Code) report(f *ui.Frame, r cell.Rect) {
	if !f.Reporting() {
		return
	}
	nd := ui.Node{ID: c.ID, Name: c.Name, Kind: "code", Label: c.Language(), Value: c.Source, Rect: r,
		Acts: ui.CanPress, Cursor: -1}
	if c.Focused {
		nd.Flags |= ui.NodeFocused
	}
	f.Report(&nd)
}

func (c *Code) copy() ui.Action {
	c.copied = c.now
	if c.copied.IsZero() {
		c.copied = time.Now()
	}
	return ui.Action{Kind: ui.Copy, Text: c.Source}
}

// Update handles a key, a click or the wheel.
func (c *Code) Update(ev ui.Event) ui.Action {
	switch ev.Kind {
	case ui.KeyEvent:
		if !c.Focused {
			return ui.Action{}
		}
		lo, hi := c.Selection()
		switch {
		case ev.Is("ctrl+c") && hi > lo:
			return ui.Action{Kind: ui.Copy, Text: c.Selected()}
		case ev.Is("ctrl+a"):
			c.anchor, c.caret = 0, len(c.text)
			return ui.Action{Kind: ui.Handled}
		case ev.Is("esc", "escape") && hi > lo:
			c.anchor = c.caret
			return ui.Action{Kind: ui.Handled}
		case ev.Is("c", "y"):
			return c.copy()
		case ev.Is("w"):
			c.Wrap = !c.Wrap
			c.rowsSet = false
			return ui.Action{Kind: ui.Change}
		case ev.Is("left", "h") && !c.Wrap:
			c.left = max(0, c.left-4)
			return ui.Action{Kind: ui.Handled}
		case ev.Is("right", "l") && !c.Wrap:
			c.left += 4
			return ui.Action{Kind: ui.Handled}
		case ev.Is("home") && !c.Wrap:
			c.left = 0
		}
		return c.scroll.Update(ev)
	case ui.MouseEvent:
		m := ev.Mouse
		if m.Action == ui.Press && m.Button == ui.Left {
			switch {
			case inside(c.copyAt, m.X, m.Y):
				return c.copy()
			case inside(c.wrapAt, m.X, m.Y):
				c.Wrap = !c.Wrap
				c.rowsSet = false
				return ui.Action{Kind: ui.Change}
			}
		}
		if a, ok := c.selectMouse(m); ok {
			return a
		}
		if (m.Button == ui.WheelLeft || m.Button == ui.WheelRight) && inside(c.view, m.X, m.Y) && !c.Wrap {
			if m.Button == ui.WheelLeft {
				c.left = max(0, c.left-4)
			} else {
				c.left += 4
			}
			return ui.Action{Kind: ui.Handled}
		}
		return c.scroll.Update(ev)
	}
	return ui.Action{}
}
