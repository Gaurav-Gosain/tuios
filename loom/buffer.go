package loom

import (
	"image/color"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
)

// Buffer is a surface's picture: Height rows of Width cells. It renders to
// ANSI text or to plain text, and a host reads its cells to composite.
type Buffer struct {
	b     *cell.Buffer
	lines uv.Lines
	looks []look
	gen   uint32
	runes map[uint32]string
	under cell.Color
}

type look struct {
	st   uv.Style
	link uv.Link
	ok   bool
}

// NewBuffer returns a blank buffer of w by h cells, such as the one Frame
// draws into.
func NewBuffer(w, h int) *Buffer { return newBuffer(w, h, nil) }

func newBuffer(w, h int, tab *cell.Table) *Buffer {
	return &Buffer{b: cell.NewBuffer(max(0, min(w, maxSide)), max(0, min(h, maxSide)), tab)}
}

// Cell is one cell of a Buffer. Content is one grapheme, empty for the
// second cell of a wide grapheme, which has Width 0. A nil colour is the
// terminal's own.
type Cell struct {
	Content                                         string
	Width                                           int
	Fg, Bg                                          color.Color
	Bold, Faint, Italic, Underline, Strike, Reverse bool
	// Link is the cell's OSC 8 target. It is set only when the surface's
	// Options.Hyperlinks is on.
	Link string
}

// Width returns the width in cells.
func (b *Buffer) Width() int { return b.b.W }

// Height returns the height in cells.
func (b *Buffer) Height() int { return b.b.H }

// Cells returns the cells as a tuios.dev/cell buffer, which a host blits
// into its own with Blit. The buffer belongs to b.
func (b *Buffer) Cells() *cell.Buffer { return b.b }

// Cell returns the cell at x, y, or a blank cell outside the buffer.
func (b *Buffer) Cell(x, y int) Cell {
	if x < 0 || y < 0 || x >= b.b.W || y >= b.b.H {
		return Cell{Content: " ", Width: 1}
	}
	c := b.b.Cells[y*b.b.W+x]
	if c.Width == 0 {
		return Cell{}
	}
	l := b.look(c.Style)
	s := &l.st
	return Cell{
		Content: b.content(c), Width: int(c.Width), Fg: s.Fg, Bg: s.Bg,
		Bold: s.Attrs&uv.AttrBold != 0, Faint: s.Attrs&uv.AttrFaint != 0,
		Italic: s.Attrs&uv.AttrItalic != 0, Underline: s.Underline != 0,
		Strike: s.Attrs&uv.AttrStrikethrough != 0, Reverse: s.Attrs&uv.AttrReverse != 0,
		Link: l.link.URL,
	}
}

// String returns the text of the buffer, with no styles.
func (b *Buffer) String() string { return b.sync().String() }

// Render returns the buffer as ANSI text: SGR styles, and OSC 8 links when
// they are on.
func (b *Buffer) Render() string { return b.sync().Render() }

func (b *Buffer) sync() uv.Lines {
	w, h := b.b.W, b.b.H
	if len(b.lines) != h || (h > 0 && len(b.lines[0]) != w) {
		b.lines = make(uv.Lines, h)
		for y := range b.lines {
			b.lines[y] = make(uv.Line, w)
		}
		b.b.TouchAll()
	}
	if b.gen != b.b.Tab.Gen() {
		b.b.TouchAll()
	}
	for y := range h {
		if !b.b.IsDirty(y) {
			continue
		}
		row, line := b.b.Row(y), b.lines[y]
		for x, c := range row {
			if c.Width == 0 {
				line[x] = uv.Cell{}
				continue
			}
			l := b.look(c.Style)
			line[x] = uv.Cell{Content: b.content(c), Width: int(c.Width), Style: l.st, Link: l.link}
		}
	}
	b.b.ClearDirty()
	return b.lines
}

func (b *Buffer) look(id uint16) *look {
	tab := b.b.Tab
	if b.gen != tab.Gen() {
		b.gen = tab.Gen()
		clear(b.looks)
	}
	if int(id) >= len(b.looks) {
		b.looks = append(b.looks, make([]look, int(id)+1-len(b.looks))...)
	}
	l := &b.looks[id]
	if l.ok {
		return l
	}
	st := tab.StyleOf(id)
	l.st = uv.Style{Fg: fromCell(st.Fg), Bg: fromCell(st.Bg), Attrs: uvAttrs(st.Attrs)}
	if b.under != 0 && st.Bg == b.under {
		l.st.Bg = nil
	}
	if st.Underline != cell.NoUnderline {
		l.st.Underline = uv.UnderlineSingle
	}
	if st.Link != 0 {
		l.link = uv.NewLink(tab.LinkOf(st.Link).URI)
	}
	l.ok = true
	return l
}

func (b *Buffer) content(c cell.Cell) string {
	switch {
	case c.Width == 0:
		return ""
	case c.Flags&cell.FlagCluster != 0:
		return b.b.Tab.ClusterOf(c.Rune)
	case c.Rune < 0x80:
		return asciiCells[c.Rune]
	}
	if s, ok := b.runes[c.Rune]; ok {
		return s
	}
	if b.runes == nil {
		b.runes = map[uint32]string{}
	}
	s := string(rune(c.Rune))
	b.runes[c.Rune] = s
	return s
}

var asciiCells = func() (out [128]string) {
	for i := range out {
		out[i] = string(rune(i))
	}
	return out
}()

func uvAttrs(a cell.Attr) uint8 {
	var out uint8
	if a&cell.Bold != 0 {
		out |= uv.AttrBold
	}
	if a&cell.Faint != 0 {
		out |= uv.AttrFaint
	}
	if a&cell.Italic != 0 {
		out |= uv.AttrItalic
	}
	if a&cell.Reverse != 0 {
		out |= uv.AttrReverse
	}
	if a&cell.Strikethrough != 0 {
		out |= uv.AttrStrikethrough
	}
	return out
}

func toCell(c color.Color) cell.Color {
	switch v := c.(type) {
	case nil:
		return cell.Default
	case ansi.BasicColor:
		return cell.ANSI(uint8(v))
	case ansi.IndexedColor:
		return cell.Index(uint8(v))
	case color.RGBA:
		return cell.RGB(v.R, v.G, v.B)
	}
	r := toRGBA(c)
	return cell.RGB(r.R, r.G, r.B)
}

func fromCell(c cell.Color) color.Color {
	switch c >> 24 {
	case 1:
		return ansi.BasicColor(c & 15)
	case 2:
		return ansi.IndexedColor(c & 0xff)
	case 3:
		return color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255}
	}
	return nil
}

func rgbaOf(c cell.Color) color.RGBA {
	if c>>24 == 3 {
		return color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255}
	}
	return toRGBA(fromCell(c))
}
