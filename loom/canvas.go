package loom

import (
	"image"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
	"tuios.dev/ui"
)

// Rect is a rectangle of cells.
type Rect = image.Rectangle

func rect(x, y, w, h int) Rect { return image.Rect(x, y, x+max(w, 0), y+max(h, 0)) }

const (
	attrBold uint8 = 1 << iota
	attrFaint
	attrItalic
	attrReverse
	attrStrike
	attrUnderline
)

type style struct {
	fg, bg string
	attrs  uint8
	link   string
}

func (s style) with(bits uint8) style { s.attrs |= bits; return s }

type canvas struct {
	buf   *cell.Buffer
	pens  *pens
	kf    **ui.Frame
	clip  Rect
	pal   *Palette
	g     *glyphs
	cells *int
	links map[image.Point]string
	osc8  bool
}

func (c *canvas) withClip(r Rect) *canvas {
	cp := *c
	cp.clip = c.clip.Intersect(r)
	return &cp
}

func (c *canvas) fill(r Rect, ground string) {
	r = r.Intersect(c.clip)
	if r.Empty() {
		return
	}
	id := c.pens.id(cell.Default, c.pal.cell(ground), 0, "")
	if c.cells != nil {
		*c.cells += r.Dx() * r.Dy()
	}
	c.buf.Fill(cell.Rect{X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()}, cell.BlankStyle(id))
	if c.links != nil {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				delete(c.links, image.Point{x, y})
			}
		}
	}
}

func (c *canvas) bgAt(x, y int) cell.Color {
	return c.buf.Tab.StyleOf(c.buf.Cells[y*c.buf.W+x].Style).Bg
}

func (c *canvas) put(x, y int, g string, w int, st style) {
	if !(image.Point{x, y}.In(c.clip)) || x+w > c.clip.Max.X || y < 0 || y >= c.buf.H || x < 0 || x >= c.buf.W {
		return
	}
	fg := st.fg
	if fg == "" {
		fg = "fg"
	}
	bg := c.pal.cell(st.bg)
	if st.bg == "" {
		bg = c.bgAt(x, y)
	}
	link := ""
	if st.link != "" && c.osc8 {
		link = st.link
	}
	id := c.pens.id(c.pal.cell(fg), bg, st.attrs, link)
	if c.links != nil {
		if st.link != "" {
			for k := range w {
				c.links[image.Point{x + k, y}] = st.link
			}
		} else {
			for k := range w {
				delete(c.links, image.Point{x + k, y})
			}
		}
	}
	if c.cells != nil {
		*c.cells += w
	}
	c.buf.Set(x, y, c.pens.cell(g, w, id))
}

type pens struct {
	tab    *cell.Table
	gen    uint32
	m      map[penKey]uint16
	last   penKey
	lastID uint16
	lastOK bool
}

type penKey struct {
	fg, bg cell.Color
	attrs  uint8
	link   string
}

func (p *pens) id(fg, bg cell.Color, attrs uint8, link string) uint16 {
	if p.m == nil || p.gen != p.tab.Gen() {
		if p.m == nil {
			p.m = map[penKey]uint16{}
		}
		clear(p.m)
		p.gen = p.tab.Gen()
		p.lastOK = false
	}
	k := penKey{fg, bg, attrs, link}
	if p.lastOK && k == p.last {
		return p.lastID
	}
	if id, ok := p.m[k]; ok {
		p.last, p.lastID, p.lastOK = k, id, true
		return id
	}
	st := cell.Style{Fg: fg, Bg: bg, Attrs: cellAttrs(attrs)}
	if attrs&attrUnderline != 0 {
		st.Underline = cell.SingleUnderline
	}
	if link != "" {
		st.Link = p.tab.Link(link, "")
	}
	id := p.tab.Style(st)
	p.m[k] = id
	p.last, p.lastID, p.lastOK = k, id, true
	return id
}

func (p *pens) cell(g string, w int, id uint16) cell.Cell {
	r, n := utf8.DecodeRuneInString(g)
	if n == len(g) {
		return cell.Cell{Rune: uint32(r), Style: id, Width: uint8(w)}
	}
	return cell.Cell{Rune: p.tab.Cluster(g), Style: id, Width: uint8(w), Flags: cell.FlagCluster}
}

func cellAttrs(a uint8) cell.Attr {
	var out cell.Attr
	if a&attrBold != 0 {
		out |= cell.Bold
	}
	if a&attrFaint != 0 {
		out |= cell.Faint
	}
	if a&attrItalic != 0 {
		out |= cell.Italic
	}
	if a&attrReverse != 0 {
		out |= cell.Reverse
	}
	if a&attrStrike != 0 {
		out |= cell.Strikethrough
	}
	return out
}

func (c *canvas) text(x, y int, s string, st style, limit int) int {
	end := c.clip.Max.X
	if limit >= 0 {
		end = min(end, x+limit)
	}
	for s != "" {
		g, w := nextGrapheme(&s)
		if w == 0 {
			continue
		}
		if x+w > end {
			break
		}
		if g == "\uFFFD" && c.g == &asciiGlyphs {
			g = "?"
		}
		if x >= c.clip.Min.X {
			c.put(x, y, g, w, st)
		}
		x += w
	}
	return x
}

func (c *canvas) textRight(right, y int, s string, st style) int {
	x := right - width(s)
	c.text(x, y, s, st, -1)
	return x
}

func (c *canvas) hline(x, y, n int, g string, st style) {
	for i := range n {
		c.put(x+i, y, g, 1, st)
	}
}

func nextGrapheme(s *string) (string, int) {
	if t := *s; t != "" && t[0] >= 0x20 && t[0] < 0x7f && (len(t) == 1 || t[1] < 0x80) {
		*s = t[1:]
		return t[:1], 1
	}
	g, w := ansi.FirstGraphemeCluster(*s, ansi.GraphemeWidth)
	if g == "" {
		_, size := utf8.DecodeRuneInString(*s)
		*s = (*s)[max(size, 1):]
		return "", 0
	}
	*s = (*s)[len(g):]
	r, _ := utf8.DecodeRuneInString(g)
	switch {
	case r == utf8.RuneError && !utf8.ValidString(g):
		return "�", 1
	case r < 0x20 || (r >= 0x7f && r < 0xa0):
		return "", 0
	case w > 2:
		w = 2
	}
	return g, w
}

func width(s string) int {
	n := 0
	for s != "" {
		_, w := nextGrapheme(&s)
		n += w
	}
	return n
}

func truncate(s string, n int, tail string) string {
	if n <= 0 {
		return ""
	}
	if width(s) <= n {
		return s
	}
	tw := width(tail)
	if tw > n {
		tail, tw = "", 0
	}
	var b strings.Builder
	used := 0
	for s != "" {
		g, w := nextGrapheme(&s)
		if w == 0 {
			continue
		}
		if used+w > n-tw {
			break
		}
		b.WriteString(g)
		used += w
	}
	return b.String() + tail
}

type glyphs struct {
	ellipsis, cursor, foldOpen, foldShut                                    string
	hline, vline, heavy, tl, tr, bl, br, sortUp, sortDown, dot, tabRule     string
	ruleSoft, radioOn, radioOff, check, cross, bullet, sliderKnob, scrollTh string
	scrollTrack, left, right                                                string
}

var unicodeGlyphs = glyphs{
	ellipsis: "…", cursor: "▌", foldOpen: "▾", foldShut: "▸",
	hline: "─", vline: "│", heavy: "━", tl: "╭", tr: "╮", bl: "╰", br: "╯",
	sortUp: "▲", sortDown: "▼", dot: "●", tabRule: "━", ruleSoft: "─",
	radioOn: "●", radioOff: "○", check: "✓", cross: "✕", bullet: "•",
	sliderKnob: "●", scrollTh: "┃", scrollTrack: "│", left: "‹", right: "›",
}

var asciiGlyphs = glyphs{
	ellipsis: "~", cursor: ">", foldOpen: "v", foldShut: ">",
	hline: "-", vline: "|", heavy: "=", tl: "+", tr: "+", bl: "+", br: "+",
	sortUp: "^", sortDown: "v", dot: "o", tabRule: "=", ruleSoft: "-",
	radioOn: "(*)", radioOff: "( )", check: "v", cross: "x", bullet: "*",
	sliderKnob: "O", scrollTh: "#", scrollTrack: "|", left: "<", right: ">",
}
