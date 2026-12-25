package ui

import (
	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

// Scrim dims and desaturates everything in r: what sits behind a modal.
// What draws after it floats on a new layer.
func (f *Frame) Scrim(r cell.Rect) {
	f.Float()
	f.remap(r, &f.scrim, f.scrimStyle)
}

// Shadow drops a shadow under surface r: one column on the right, and the
// lower half of the row below. It sits half a row off, under the bottom lip,
// and the corner cell is shaded whole so the two edges meet.
// There is no shadow at 16 colours and below. What draws after it floats
// on a new layer.
func (f *Frame) Shadow(r cell.Rect) {
	f.Float()
	if f.Flat() {
		return
	}
	f.remap(cell.Rect{X: r.X + r.W, Y: r.Y, W: 1, H: r.H + 1}, &f.shade, f.shadeStyle)
	y := r.Y + r.H
	if y < 0 || y >= f.Buf.H {
		return
	}
	tab := f.Buf.Tab
	lip := uint32(f.Glyph.LipBottom)
	for x := max(r.X+1, 0); x < r.X+r.W && x < f.Buf.W; x++ {
		c := f.Buf.At(x, y)
		if c.Rune == lip && c.Flags == 0 {
			st := tab.StyleOf(c.Style)
			st.Bg = f.out(shade(f.shown(st.Bg, f.ground), f.Theme.Dark()))
			c.Style = f.pair(st.Fg, st.Bg)
		} else {
			c.Style = f.shadeID(c.Style)
		}
		f.Buf.Set(x, y, c)
	}
}

func (f *Frame) pair(fg, bg cell.Color) uint16 {
	return f.Buf.Tab.Style(cell.Style{Fg: fg, Bg: bg})
}

func (f *Frame) shadeID(id uint16) uint16 {
	if int(id) < len(f.shade) && f.shade[id] != 0 {
		return f.shade[id] - 1
	}
	n := f.Buf.Tab.Style(f.shadeStyle(f.Buf.Tab.StyleOf(id)))
	f.grow(&f.shade, id)
	f.shade[id] = n + 1
	return n
}

type lipKey struct {
	g, under token.Ground
	st, us   token.State
	bottom   bool
}

// Lips draws the half-block edges of surface r on ground g: ▄ in the
// surface colour on the row above, ▀ on the row below, over the current
// context ground. The surface reads half a row taller, with soft edges.
// There are no lips at 16 colours and below.
func (f *Frame) Lips(r cell.Rect, g token.Ground) { f.LipsIn(r, g, 0) }

// LipsIn is Lips for a surface in state st, such as a hovered field.
func (f *Frame) LipsIn(r cell.Rect, g token.Ground, st token.State) {
	if f.Flat() {
		return
	}
	if f.theme != f.Theme || f.gen != f.Buf.Tab.Gen() {
		f.sync()
	}
	var id uint16
	if st == 0 && f.S == 0 {
		gi, ui := int(g)%nGround, int(f.G)%nGround
		if v := f.lipFast[gi][ui]; v != 0 {
			id = uint16(v - 1)
		} else {
			id = f.pair(cell.Color(f.Theme.Fill(g, 0).Bg), cell.Color(f.Theme.Fill(f.G, 0).Bg))
			f.lipFast[gi][ui] = uint32(id) + 1
		}
	} else {
		id = f.lip(lipKey{g: g, under: f.G, st: st, us: f.S})
	}
	f.lipRow(r.X, r.Y-1, r.W, f.Glyph.LipTop, id)
	f.lipRow(r.X, r.Y+r.H, r.W, f.Glyph.LipBottom, id)
}

func (f *Frame) lipRow(x0, y, w int, g rune, st uint16) {
	if w <= 0 {
		return
	}
	c := f.clip
	if y < c.Y || y >= c.Y+c.H {
		f.spill(x0, y)
		return
	}
	lo := max(x0, c.X)
	hi := min(x0+w, c.X+c.W)
	if x0 < c.X {
		f.spill(x0, y)
	} else if x0+w > c.X+c.W {
		f.spill(max(x0, c.X+c.W), y)
	}
	if lo < hi {
		f.Buf.Fill(cell.Rect{X: lo, Y: y, W: hi - lo, H: 1}, cell.Cell{Rune: uint32(g), Style: st, Width: 1})
	}
}

func (f *Frame) lip(k lipKey) uint16 {
	if id, ok := f.lips[k]; ok {
		return id
	}
	if f.lips == nil {
		f.lips = map[lipKey]uint16{}
	}
	id := f.pair(cell.Color(f.Theme.Fill(k.g, k.st).Bg), cell.Color(f.Theme.Fill(k.under, k.us).Bg))
	f.lips[k] = id
	return id
}

func (f *Frame) grow(cache *[]uint16, id uint16) {
	if int(id) >= len(*cache) {
		*cache = append(*cache, make([]uint16, int(id)+1-len(*cache))...)
	}
}

func (f *Frame) remap(r cell.Rect, cache *[]uint16, fn func(cell.Style) cell.Style) {
	r = r.Intersect(f.Rect())
	if r.Empty() {
		return
	}
	tab := f.Buf.Tab
	if n := tab.Styles(); n > len(*cache) {
		*cache = append(*cache, make([]uint16, n-len(*cache))...)
	}
	c := *cache
	lookup := func(id uint16) uint16 {
		if int(id) >= len(c) {
			f.grow(cache, id)
			c = *cache
		}
		to := c[id]
		if to == 0 {
			to = tab.Style(fn(tab.StyleOf(id))) + 1
			f.grow(cache, to-1)
			c = *cache
			c[id] = to
		}
		return to - 1
	}
	if r.W == f.Buf.W {
		seg := f.Buf.Cells[r.Y*f.Buf.W : (r.Y+r.H)*f.Buf.W]
		lastID := seg[0].Style
		lastTo := lookup(lastID)
		for i := range seg {
			id := seg[i].Style
			if id != lastID {
				lastID = id
				lastTo = lookup(id)
			}
			seg[i].Style = lastTo
		}
		for y := r.Y; y < r.Y+r.H; y++ {
			f.Buf.Dirty[y>>6] |= 1 << (uint(y) & 63)
		}
		return
	}
	row0 := f.Buf.Row(r.Y)[r.X : r.X+r.W]
	lastID := row0[0].Style
	lastTo := lookup(lastID)
	for y := r.Y; y < r.Y+r.H; y++ {
		row := f.Buf.Row(y)[r.X : r.X+r.W]
		for i := range row {
			id := row[i].Style
			if id != lastID {
				lastID = id
				lastTo = lookup(id)
			}
			row[i].Style = lastTo
		}
		f.Buf.Dirty[y>>6] |= 1 << (uint(y) & 63)
	}
}

func (f *Frame) shown(c cell.Color, def token.RGB) token.RGB {
	if c == cell.Default {
		return def
	}
	return f.Theme.Shown(token.Color(c))
}

func (f *Frame) out(c token.RGB) cell.Color {
	switch f.Theme.Depth() {
	case token.TrueColor:
		return cell.Color(token.Truecolor(c))
	case token.Color256:
		return cell.Color(token.Indexed(token.To256(c)))
	}
	return cell.Default
}

func (f *Frame) scrimStyle(s cell.Style) cell.Style {
	switch f.Theme.Depth() {
	case token.Color16:
		s.Fg, s.Bg = cell.ANSI(8), cell.Default
		s.Attrs &^= cell.Bold | cell.Reverse
		s.Underline = cell.NoUnderline
		return s
	case token.NoColor:
		s.Attrs = s.Attrs&^(cell.Bold|cell.Reverse) | cell.Faint
		return s
	}
	grey := f.Theme.Depth() == token.Color256
	dark := f.Theme.Dark()
	s.Fg = f.out(scrim(f.shown(s.Fg, f.inkRGB), dark, grey))
	s.Bg = f.out(scrim(f.shown(s.Bg, f.ground), dark, grey))
	s.Attrs &^= cell.Bold
	return s
}

// Fade carries the ink in r toward its ground: alpha 1 leaves it, alpha 0
// hides it. Alpha is taken in eighths, so a fade has nine distinct frames
// and each keeps its own style map. At 16 colours and below a fade under
// one half draws faint.
func (f *Frame) Fade(r cell.Rect, alpha float64) {
	k := int(alpha*8 + 0.5)
	if k >= 8 {
		return
	}
	k = max(k, 0)
	f.fadeK = k
	f.remap(r, &f.fade[k], f.fadeStyle)
}

func (f *Frame) fadeStyle(s cell.Style) cell.Style {
	a := float64(f.fadeK) / 8
	if f.Flat() {
		if a < 0.5 {
			s.Attrs |= cell.Faint
		}
		return s
	}
	bg := f.shown(s.Bg, f.ground)
	s.Fg = f.out(token.Mix(bg, f.shown(s.Fg, f.inkRGB), a))
	if s.Underline != 0 {
		s.Ul = s.Fg
	}
	return s
}

func (f *Frame) shadeStyle(s cell.Style) cell.Style {
	dark := f.Theme.Dark()
	s.Fg = f.out(shade(f.shown(s.Fg, f.inkRGB), dark))
	s.Bg = f.out(shade(f.shown(s.Bg, f.ground), dark))
	return s
}

func scrim(c token.RGB, dark, grey bool) token.RGB {
	v := c.Lab()
	if dark {
		v.L *= 0.6
	} else {
		v.L = v.L*0.9 + 0.03
	}
	v.A *= 0.3
	v.B *= 0.3
	if grey {
		v.A, v.B = 0, 0
	}
	return v.RGB()
}

func shade(c token.RGB, dark bool) token.RGB {
	v := c.Lab()
	if dark {
		v.L *= 0.72
	} else {
		v.L *= 0.94
	}
	return v.RGB()
}
