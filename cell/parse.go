package cell

import (
	"strings"

	"tuios.dev/cellstr"
)

// Parse writes s from x, y and returns the position after the last cell. It
// reads SGR (colours, attributes, underline styles and colours) and OSC 8
// hyperlinks, starting from style base. A newline moves to the next row at
// the starting x. Other escape sequences and control bytes are dropped. Text
// past the right edge is clipped.
func (b *Buffer) Parse(x, y int, s string, base uint16) (int, int) {
	x0 := x
	cur := base
	for len(s) > 0 {
		if n := cellstr.PrintableASCII(s); n > 0 {
			if y >= 0 && y < b.H {
				x = b.SetString(x, y, s[:n], cur)
			}
			s = s[n:]
			continue
		}
		size, w, kind := cellstr.Next(s)
		tok := s[:size]
		s = s[size:]
		switch kind {
		case cellstr.Escape:
			cur = b.Tab.applyEscape(cur, tok)
		case cellstr.Control:
			if tok[0] == '\n' {
				x, y = x0, y+1
			}
		default:
			if w == 0 || y < 0 || y >= b.H {
				continue
			}
			if x >= 0 && x+w <= b.W {
				b.Set(x, y, b.textCell(tok, w, cur))
			}
			x += w
		}
	}
	return x, y
}

type sgrKey struct {
	from uint16
	seq  string
}

// applyEscape returns the style after escape sequence seq, starting from
// style id from.
func (t *Table) applyEscape(from uint16, seq string) uint16 {
	isSGR := len(seq) >= 3 && seq[1] == '[' && seq[len(seq)-1] == 'm'
	isLink := strings.HasPrefix(seq, "\x1b]8;")
	if !isSGR && !isLink {
		return from
	}
	k := sgrKey{from, seq}
	if id, ok := t.sgrMemo[k]; ok {
		return id
	}
	st := t.StyleOf(from)
	if isSGR {
		if !applySGR(&st, seq[2:len(seq)-1]) {
			return from
		}
	} else {
		st.Link = t.parseLink(seq)
	}
	id := t.Style(st)
	if t.sgrMemo == nil {
		t.sgrMemo = make(map[sgrKey]uint16)
	}
	if len(t.sgrMemo) < 1<<14 {
		t.sgrMemo[sgrKey{from, strings.Clone(seq)}] = id
	}
	return id
}

func (t *Table) parseLink(seq string) uint32 {
	body := seq[4:]
	switch {
	case strings.HasSuffix(body, "\x1b\\"):
		body = body[:len(body)-2]
	case strings.HasSuffix(body, "\a"):
		body = body[:len(body)-1]
	}
	params, uri, ok := strings.Cut(body, ";")
	if !ok || uri == "" {
		return 0
	}
	id := ""
	for p := range strings.SplitSeq(params, ":") {
		if v, ok := strings.CutPrefix(p, "id="); ok {
			id = v
		}
	}
	return t.Link(uri, id)
}

// sgrParams walks SGR parameters. A parameter is a number with optional
// colon sub-parameters.
type sgrParams struct {
	s string
	i int
}

// next returns the next number and whether it ended in a colon. Missing
// numbers are 0.
func (p *sgrParams) next() (n int, colon, ok bool) {
	if p.i > len(p.s) {
		return 0, false, false
	}
	for p.i < len(p.s) {
		c := p.s[p.i]
		p.i++
		switch {
		case c >= '0' && c <= '9':
			if n < 1<<16 {
				n = n*10 + int(c-'0')
			}
		case c == ':':
			return n, true, true
		case c == ';':
			return n, false, true
		}
	}
	p.i++
	return n, false, true
}

// applySGR changes st by the parameters ps. It reports false for a private
// or intermediate form that is not plain SGR.
func applySGR(st *Style, ps string) bool {
	for i := 0; i < len(ps); i++ {
		if c := ps[i]; c < '0' || c > ';' {
			return false
		}
	}
	if ps == "" {
		*st = Style{Link: st.Link}
		return true
	}
	p := sgrParams{s: ps}
	for {
		n, colon, ok := p.next()
		if !ok {
			return true
		}
		switch {
		case n == 0:
			*st = Style{Link: st.Link}
		case n == 1:
			st.Attrs |= Bold
		case n == 2:
			st.Attrs |= Faint
		case n == 3:
			st.Attrs |= Italic
		case n == 4:
			st.Underline = SingleUnderline
			if colon {
				u, _, _ := p.next()
				if u <= int(DashedUnderline) {
					st.Underline = Underline(u)
				}
			}
		case n == 5:
			st.Attrs |= Blink
		case n == 6:
			st.Attrs |= RapidBlink
		case n == 7:
			st.Attrs |= Reverse
		case n == 8:
			st.Attrs |= Conceal
		case n == 9:
			st.Attrs |= Strikethrough
		case n == 21:
			st.Underline = DoubleUnderline
		case n == 22:
			st.Attrs &^= Bold | Faint
		case n == 23:
			st.Attrs &^= Italic
		case n == 24:
			st.Underline = NoUnderline
		case n == 25:
			st.Attrs &^= Blink | RapidBlink
		case n == 27:
			st.Attrs &^= Reverse
		case n == 28:
			st.Attrs &^= Conceal
		case n == 29:
			st.Attrs &^= Strikethrough
		case n >= 30 && n <= 37:
			st.Fg = ANSI(uint8(n - 30))
		case n == 38:
			st.Fg = p.extColor(colon)
		case n == 39:
			st.Fg = Default
		case n >= 40 && n <= 47:
			st.Bg = ANSI(uint8(n - 40))
		case n == 48:
			st.Bg = p.extColor(colon)
		case n == 49:
			st.Bg = Default
		case n == 53:
			st.Attrs |= Overline
		case n == 55:
			st.Attrs &^= Overline
		case n == 58:
			st.Ul = p.extColor(colon)
		case n == 59:
			st.Ul = Default
		case n >= 90 && n <= 97:
			st.Fg = ANSI(uint8(n - 90 + 8))
		case n >= 100 && n <= 107:
			st.Bg = ANSI(uint8(n - 100 + 8))
		}
	}
}

// extColor reads the rest of an extended colour: 5;n, 2;r;g;b, or the colon
// forms 5:n, 2:r:g:b and 2::r:g:b (with a colour space id).
func (p *sgrParams) extColor(colon bool) Color {
	kind, more, ok := p.next()
	if !ok {
		return Default
	}
	switch kind {
	case 5:
		n, _, _ := p.next()
		return Index(uint8(n))
	case 2:
		var v [4]int
		k := 0
		if colon {
			for more && k < 4 {
				v[k], more, _ = p.next()
				k++
			}
			for more {
				_, more, _ = p.next()
			}
			if k == 4 {
				v[0], v[1], v[2] = v[1], v[2], v[3]
			}
		} else {
			for k < 3 {
				n, _, ok := p.next()
				if !ok {
					break
				}
				v[k] = n
				k++
			}
		}
		return RGB(uint8(v[0]), uint8(v[1]), uint8(v[2]))
	}
	for colon && more {
		_, more, _ = p.next()
	}
	return Default
}

// Cache keeps parsed strings so that a string drawn again on the next frame
// costs a map lookup and a copy instead of a parse. It is the bridge for
// code that renders styled strings, such as Lip Gloss output.
type Cache struct {
	tab   *Table
	gen   uint32
	m     map[string]*block
	frame uint32
	keep  uint32
}

type block struct {
	buf    *Buffer
	widths []int
	last   uint32
}

// NewCache returns a cache whose entries share tab and live for keep frames
// after their last use.
func NewCache(tab *Table, keep int) *Cache {
	return &Cache{tab: tab, gen: tab.gen, m: make(map[string]*block), keep: uint32(max(keep, 1))}
}

// Len returns how many strings the cache holds.
func (c *Cache) Len() int { return len(c.m) }

func (c *Cache) get(s string) *block {
	if c.gen != c.tab.gen {
		clear(c.m)
		c.gen = c.tab.gen
	}
	if b, ok := c.m[s]; ok {
		b.last = c.frame
		return b
	}
	lines := strings.Count(s, "\n") + 1
	widths := make([]int, 0, lines)
	w := 0
	for line := range strings.SplitSeq(s, "\n") {
		lw := cellstr.Width(line)
		widths = append(widths, lw)
		w = max(w, lw)
	}
	b := &block{buf: NewBuffer(w, lines, c.tab), widths: widths, last: c.frame}
	b.buf.Parse(0, 0, s, 0)
	c.m[strings.Clone(s)] = b
	return b
}

// Size returns the width and height of s in cells, parsing it once.
func (c *Cache) Size(s string) (w, h int) {
	b := c.get(s)
	return b.buf.W, b.buf.H
}

// Draw writes s at x, y of dst, which must share the cache's table, and
// returns the size of s.
func (c *Cache) Draw(dst *Buffer, x, y int, s string) (w, h int) {
	b := c.get(s)
	for i, lw := range b.widths {
		b.buf.Blit(dst, x, y+i, Rect{0, i, lw, 1})
	}
	return b.buf.W, b.buf.H
}

// EndFrame ends a frame: entries not used for keep frames are dropped.
func (c *Cache) EndFrame() {
	c.frame++
	for k, b := range c.m {
		if c.frame-b.last > c.keep {
			delete(c.m, k)
		}
	}
}
