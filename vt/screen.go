package vt

import (
	uv "github.com/charmbracelet/ultraviolet"
)

type screen struct {
	cb         *Callbacks
	buf        *grid
	cur, saved Cursor
	savedExtra savedExtras
	scroll     uv.Rectangle
	scrollback *Scrollback
	lineShift  func(y, n int, area uv.Rectangle)
	wideCol    bool
	wideColX   int
	wideColAt  uv.Position
	penID      uint16
	penTabGen  uint32
	penValid   bool
}

func (s *screen) invalidatePen() {
	s.penValid = false
}

func (s *screen) setCursorState(c Cursor) {
	s.cur = c
	s.penValid = false
}

func (s *screen) setResetPen() {
	if s.cur.Link.URL == "" && s.cur.Link.Params == "" {
		s.penID = 0
		s.penTabGen = s.buf.tabGen
		s.penValid = true
		return
	}
	s.penValid = false
}

func (s *screen) curPenID() (uint16, bool) {
	if s.penValid && s.penTabGen == s.buf.tabGen {
		return s.penID, true
	}
	id, ok := s.buf.penStyleID(&s.cur.Pen, &s.cur.Link)
	if ok {
		s.penID = id
		s.penTabGen = s.buf.tabGen
		s.penValid = true
	}
	return id, ok
}

func (s *screen) cursorCol() int {
	if s.wideCol && s.cur.Position == s.wideColAt {
		return s.wideColX
	}
	return s.cur.X
}

func newScreen(w, h int) *screen {
	s := screen{}
	s.scrollback = NewScrollback(0)
	s.buf = newGrid(w, h)
	s.scroll = s.buf.Bounds()
	return &s
}

func newAltScreen() *screen {
	s := screen{}
	s.buf = newGrid(1, 1)
	s.scroll = s.buf.Bounds()
	return &s
}

func (s *screen) Reset() {
	s.buf.Clear()
	s.setCursorState(Cursor{})
	s.saved = Cursor{}
	s.savedExtra = savedExtras{}
	s.scroll = s.buf.Bounds()
}

func (s *screen) Bounds() uv.Rectangle {
	return s.buf.Bounds()
}

func (s *screen) CellAt(x int, y int) *uv.Cell {
	return s.buf.CellAt(x, y)
}

func (s *screen) SetCell(x, y int, c *uv.Cell) {
	s.wideCol = false
	pre, ok := s.buf.at(x, y)
	wasPaired := ok && (pre.width() > 1 || pre.spacer())
	if x == 0 && wasPaired && c != nil && c.Width == 1 {
		if s.buf.padded(y - 1) {
			s.buf.wrap[y-1] &^= rowPadded
		} else if sb := s.scrollback; y == 0 && sb != nil && sb.lineFlags(sb.Len()-1)&rowPadded != 0 {
			sb.setWrapped(sb.Len()-1, true)
		}
	}
	s.buf.SetCell(x, y, c)
	if !wasPaired && (c == nil || c.Width <= 1) {
		return
	}
	w := 1
	if c != nil && c.Width > 1 {
		w = c.Width
	}
	for _, nx := range [2]int{x - 1, x + w} {
		if nx < 0 {
			continue
		}
		if nc, ok := s.buf.at(nx, y); !ok || !nc.spacer() {
			continue
		}
		if lead, ok := s.buf.at(nx-1, y); nx > 0 && ok && lead.width() == 2 {
			continue
		}
		s.buf.SetCell(nx, y, nil)
	}
}

func (s *screen) setRuneCell(x, y int, cc cell, w int) {
	s.wideCol = false
	pre, ok := s.buf.at(x, y)
	wasPaired := ok && (pre.width() > 1 || pre.spacer())
	if x == 0 && wasPaired && w == 1 {
		if s.buf.padded(y - 1) {
			s.buf.wrap[y-1] &^= rowPadded
		} else if sb := s.scrollback; y == 0 && sb != nil && sb.lineFlags(sb.Len()-1)&rowPadded != 0 {
			sb.setWrapped(sb.Len()-1, true)
		}
	}
	g := s.buf
	g.dropTail(y)
	if !g.rows[y].live {
		g.makeLive(y)
	}
	r := &g.rows[y]
	if cc.w != 0 {
		r.noteWide(x, w)
	}
	lo, hi := lineSet(r.cells, x, cc)
	r.touch(lo, hi)
	if g.prot != nil {
		g.clearProtected(y, x, x+w)
	}
	g.raiseExt(y, x+w)
	for _, nx := range [2]int{x - 1, x + w} {
		if nx < 0 {
			continue
		}
		if nc, ok := g.at(nx, y); !ok || !nc.spacer() {
			continue
		}
		if lead, ok := g.at(nx-1, y); nx > 0 && ok && lead.width() == 2 {
			continue
		}
		g.SetCell(nx, y, nil)
	}
}

func (s *screen) Height() int {
	return s.buf.Height()
}

func (s *screen) Resize(width int, height int) {
	s.shrinkRows(height)
	s.buf.Resize(width, height)
	s.blankWideRunesCutByTheEdge()
	s.scroll = s.buf.Bounds()

	s.cur.X = clamp(s.cur.X, 0, max(s.buf.Width()-1, 0))
	s.cur.Y = clamp(s.cur.Y, 0, max(s.buf.Height()-1, 0))
	s.saved.Y = clamp(s.saved.Y, 0, max(s.buf.Height()-1, 0))
}

func (s *screen) shrinkRows(height int) {
	excess := s.buf.Height() - height
	if excess <= 0 {
		return
	}
	for y := s.buf.Height() - 1; excess > 0 && y > s.cur.Y && !s.buf.holdsText(y); y-- {
		excess--
		s.buf.truncateRows(y)
	}
	if excess <= 0 {
		return
	}
	s.scroll = s.buf.Bounds()
	s.rotateWholeScreenUp(excess, s.scrollback != nil)
	if s.wideCol && s.cur.Position == s.wideColAt {
		s.wideColAt.Y = max(s.wideColAt.Y-excess, 0)
	}
	s.cur.Y = max(s.cur.Y-excess, 0)
	s.saved.Y = max(s.saved.Y-excess, 0)
}

func (s *screen) blankWideRunesCutByTheEdge() {
	x := s.buf.Width() - 1
	if x < 0 {
		return
	}
	for y := range s.buf.Height() {
		if c := s.buf.CellAt(x, y); c != nil && c.Width > 1 {
			s.buf.SetCell(x, y, nil)
		}
	}
}

func (s *screen) Width() int {
	return s.buf.Width()
}

func (s *screen) Clear() {
	s.ClearArea(s.Bounds())
}

func (s *screen) ClearArea(area uv.Rectangle) {
	s.buf.ClearArea(area)
}

func (s *screen) Fill(c *uv.Cell) {
	s.FillArea(c, s.Bounds())
}

func (s *screen) FillArea(c *uv.Cell, area uv.Rectangle) {
	s.buf.FillArea(c, area)
}

func (s *screen) setHorizontalMargins(left, right int) {
	s.scroll.Min.X = left
	s.scroll.Max.X = right
}

func (s *screen) setVerticalMargins(top, bottom int) {
	s.scroll.Min.Y = top
	s.scroll.Max.Y = bottom
}

func (s *screen) setCursorX(x int, margins bool) {
	s.setCursor(x, s.cur.Y, margins)
}

func (s *screen) setCursor(x, y int, margins bool) {
	old := s.cur.Position
	w := max(1, s.buf.Width())
	h := max(1, s.buf.Height())
	if !margins {
		x = clamp(x, 0, w-1)
		y = clamp(y, 0, h-1)
	} else {
		minX := min(s.scroll.Min.X, w-1)
		maxX := max(minX+1, s.scroll.Max.X)
		x = clamp(s.scroll.Min.X+x, minX, maxX-1)

		minY := min(s.scroll.Min.Y, h-1)
		maxY := max(minY+1, s.scroll.Max.Y)
		y = clamp(s.scroll.Min.Y+y, minY, maxY-1)
	}
	s.cur.X, s.cur.Y = x, y

	if s.cb.CursorPosition != nil && (old.X != x || old.Y != y) {
		s.cb.CursorPosition(old, uv.Pos(x, y))
	}
}

func (s *screen) moveCursor(dx, dy int) {
	scroll := s.scroll
	old := s.cur.Position
	if old.X < scroll.Min.X {
		scroll.Min.X = 0
	}
	if old.X >= scroll.Max.X {
		scroll.Max.X = s.buf.Width()
	}

	if old.Y < scroll.Min.Y {
		scroll.Min.Y = 0
	}
	if old.Y >= scroll.Max.Y {
		scroll.Max.Y = s.buf.Height()
	}

	y := clamp(s.cur.Y+dy, scroll.Min.Y, scroll.Max.Y-1)
	x := clamp(s.cur.X+dx, scroll.Min.X, scroll.Max.X-1)

	s.cur.X, s.cur.Y = x, y

	if s.cb.CursorPosition != nil && (old.X != x || old.Y != y) {
		s.cb.CursorPosition(old, uv.Pos(x, y))
	}
}

func (s *screen) Cursor() Cursor {
	return s.cur
}

func (s *screen) CursorPosition() (x, y int) {
	return s.cur.X, s.cur.Y
}

func (s *screen) ScrollRegion() uv.Rectangle {
	return s.scroll
}

func (s *screen) SaveCursor() {
	s.saved = s.cur
}

type savedExtras struct {
	phantom    bool
	origin     bool
	charsets   [4]CharSet
	charsetIDs [4]byte
	gl, gr     int
}

func (s *screen) RestoreCursor() {
	old := s.cur.Position
	hidden := s.cur.Hidden
	c := s.saved
	c.Hidden = hidden
	s.setCursorState(c)
	s.cur.X = clamp(s.cur.X, 0, max(s.buf.Width()-1, 0))
	s.cur.Y = clamp(s.cur.Y, 0, max(s.buf.Height()-1, 0))

	if s.cb.CursorPosition != nil && (old.X != s.cur.X || old.Y != s.cur.Y) {
		s.cb.CursorPosition(old, s.cur.Position)
	}
}

func (s *screen) setCursorHidden(hidden bool) {
	changed := s.cur.Hidden != hidden
	s.cur.Hidden = hidden
	if changed && s.cb.CursorVisibility != nil {
		s.cb.CursorVisibility(!hidden)
	}
}

func (s *screen) cursorPen() uv.Style {
	return s.cur.Pen
}

func (s *screen) cursorLink() uv.Link {
	return s.cur.Link
}

func (s *screen) ShowCursor() {
	s.setCursorHidden(false)
}

func (s *screen) HideCursor() {
	s.setCursorHidden(true)
}

func (s *screen) InsertCell(n int) {
	s.insertCellAt(s.cur.X, s.cur.Y, n)
}

func (s *screen) insertCellAt(x, y, n int) {
	if n <= 0 {
		return
	}

	n, ok := s.shiftBounds(x, y, n)
	if !ok {
		return
	}
	s.buf.insertCells(x, y, n, s.scroll.Max.X, s.blankCell())
}

func (s *screen) DeleteCell(n int) {
	if n <= 0 {
		return
	}

	x, y := s.cur.X, s.cur.Y
	n, ok := s.shiftBounds(x, y, n)
	if !ok {
		return
	}
	s.buf.deleteCells(x, y, n, s.scroll.Max.X, s.blankCell())
}

func (s *screen) shiftBounds(x, y, n int) (int, bool) {
	area := s.scroll
	if n <= 0 || y < 0 || y >= s.buf.Height() ||
		x < area.Min.X || x >= area.Max.X || x >= s.buf.Width() {
		return 0, false
	}
	if x+n > area.Max.X {
		n = area.Max.X - x
	}
	if !s.buf.hasRow(y) && s.blankCell() == nil {
		return 0, false
	}
	return n, true
}

func (s *screen) ScrollUp(n int) {
	if n <= 0 {
		return
	}

	scroll := s.scroll
	width := s.buf.Width()

	save := s.scrollback != nil && scroll.Min.Y == 0 && scroll.Min.X == 0 && scroll.Dx() == width

	if s.cb.CursorPosition == nil && s.rotateWholeScreenUp(n, save) {
		return
	}
	x, y := s.CursorPosition()
	s.setCursor(s.cur.X, 0, true)
	if !s.rotateWholeScreenUp(n, save) {
		if save {
			s.buf.pushRows(s.scrollback, scroll.Min.Y, min(n, scroll.Dy()))
		}
		s.deleteLine(n, !save)
	}
	s.setCursor(x, y, false)
}

func (s *screen) rotateWholeScreenUp(n int, save bool) bool {
	height := s.buf.Height()
	area := s.scroll
	if height == 0 || area.Min.X != 0 || area.Min.Y != 0 ||
		area.Max.Y != height || area.Dx() != s.buf.Width() {
		return false
	}

	if n >= height {
		n = height
	}

	if save {
		s.buf.pushRows(s.scrollback, 0, n)
	}
	s.buf.scrollWindow(n)

	s.buf.blankRows(height-n, height, s.blankCell())
	if !save && s.lineShift != nil {
		s.lineShift(0, -n, area)
	}
	return true
}

func (s *screen) ScrollDown(n int) {
	x, y := s.CursorPosition()
	s.setCursor(s.cur.X, 0, true)
	s.InsertLine(n)
	s.setCursor(x, y, false)
}

func (s *screen) InsertLine(n int) bool {
	if n <= 0 {
		return false
	}

	x, y := s.cur.X, s.cur.Y

	if y < s.scroll.Min.Y || y >= s.scroll.Max.Y ||
		x < s.scroll.Min.X || x >= s.scroll.Max.X {
		return false
	}

	s.buf.InsertLineArea(y, n, s.blankCell(), s.scroll)
	s.blankWideRunesCutByMargins()
	if s.lineShift != nil {
		s.lineShift(y, n, s.scroll)
	}

	return true
}

func (s *screen) DeleteLine(n int) bool {
	return s.deleteLine(n, true)
}

func (s *screen) deleteLine(n int, report bool) bool {
	if n <= 0 {
		return false
	}

	scroll := s.scroll
	x, y := s.cur.X, s.cur.Y

	if y < scroll.Min.Y || y >= scroll.Max.Y ||
		x < scroll.Min.X || x >= scroll.Max.X {
		return false
	}

	s.buf.DeleteLineArea(y, n, s.blankCell(), scroll)
	s.blankWideRunesCutByMargins()
	if report && s.lineShift != nil {
		s.lineShift(y, -n, scroll)
	}

	return true
}

func (s *screen) blankWideRunesCutByMargins() {
	w := s.buf.Width()
	for _, x := range [2]int{s.scroll.Min.X, s.scroll.Max.X} {
		if x <= 0 || x >= w {
			continue
		}
		for y := s.scroll.Min.Y; y < s.scroll.Max.Y; y++ {
			if lead := s.buf.CellAt(x-1, y); lead != nil && lead.Width > 1 {
				var keep *uv.Cell
				if c := s.buf.CellAt(x, y); c != nil && (c.Width != 0 || c.Content != "") {
					saved := *c
					keep = &saved
				}
				s.buf.SetCell(x-1, y, nil)
				if keep != nil {
					s.buf.SetCell(x, y, keep)
				}
			}
			if cont := s.buf.CellAt(x, y); cont != nil && cont.Width == 0 && cont.Content == "" {
				s.buf.SetCell(x, y, nil)
			}
		}
	}
}

func (s *screen) withBlankPen(fn func()) {
	bg := s.cur.Pen.Bg
	s.cur.Pen.Bg = nil
	s.penValid = false
	defer func() {
		s.cur.Pen.Bg = bg
		s.penValid = false
	}()
	fn()
}

func (s *screen) blankCell() *uv.Cell {
	if s.cur.Pen.Bg == nil {
		return nil
	}

	c := uv.EmptyCell
	c.Style.Bg = s.cur.Pen.Bg
	return &c
}

func (s *screen) Scrollback() *Scrollback {
	return s.scrollback
}

func (s *screen) DisableScrollback() {
	s.scrollback = nil
}

func (s *screen) ClearScrollback() {
	if s.scrollback != nil {
		s.scrollback.Clear()
		s.scrollback.epoch++
	}
}

func (s *screen) ScrollbackLen() int {
	if s.scrollback == nil {
		return 0
	}
	return s.scrollback.Len()
}

func (s *screen) ScrollbackLine(index int) uv.Line {
	if s.scrollback == nil {
		return nil
	}
	return s.scrollback.Line(index)
}

func (s *screen) SetScrollbackMaxLines(maxLines int) {
	if s.scrollback != nil {
		s.scrollback.SetMaxLines(maxLines)
	}
}
