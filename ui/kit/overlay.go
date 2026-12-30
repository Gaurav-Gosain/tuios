package kit

import (
	"time"
	"unsafe"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	overlayRow = ui.DefineSlot("overlay.row", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	ringSlot   = ui.DefineSlot("ring", ui.Spec{Bg: ui.Rest, Fg: ui.Ring})
	overlayBar = ui.DefineSlot("overlay.bar", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
)

// Overlay is the presence of a floating thing: whether it shows, and how far
// its enter or exit motion has come. Dialog, Menu, Palette and Select embed
// it. The zero value is closed.
type Overlay struct {
	p      motion.Presence
	span   motion.Span
	opened bool
	still  bool
	last   time.Time
}

func (o *Overlay) now() time.Time { return o.last }

// Open shows the overlay from now, with the popover motion.
func (o *Overlay) Open(now time.Time) { o.open(now, motion.PopoverSpan) }

func (o *Overlay) open(now time.Time, s motion.Span) {
	o.span = s
	switch {
	case o.still:
		o.p = motion.Presence{}
	case o.p.Dur != s.In:
		o.p = s.Presence()
	}
	o.opened = true
	o.p.Show(now)
}

// Close starts the exit motion. Visible stays true until it ends. With
// motion off the overlay goes at once.
func (o *Overlay) Close(now time.Time) {
	o.opened = false
	if o.still {
		o.p = motion.Presence{}
	}
	o.p.Hide(now)
}

// IsOpen reports whether the overlay is open, or opening. It is false
// during the exit motion, so input goes back to the screen at once.
func (o *Overlay) IsOpen() bool { return o.opened }

// Visible reports whether the overlay draws anything at now.
func (o *Overlay) Visible(now time.Time) bool { return o.opened || o.p.Visible(now) }

func (o *Overlay) frame(f *ui.Frame) motion.Frame {
	o.last = f.Now
	o.still = f.Motion == motion.Off
	if t, ok := o.p.Next(f.Now); ok {
		f.Wake(t)
	}
	if !o.p.Visible(f.Now) && o.opened {
		return motion.Frame{Pos: 1, Alpha: 1}
	}
	return f.Motion.Mover(o.p.Value(f.Now))
}

func rise(m motion.Frame) int {
	if m.Pos < 0.5 {
		return 1
	}
	return 0
}

func surface(f *ui.Frame, r cell.Rect) ui.Ctx {
	return raiseCard(f, r, true, true)
}

func raise(f *ui.Frame, r cell.Rect, shadow bool) ui.Ctx {
	return raiseCard(f, r, shadow, false)
}

func raiseCard(f *ui.Frame, r cell.Rect, shadow, solid bool) ui.Ctx {
	if f.Flat() {
		f.Float()
		return Card(f, r, token.Overlay)
	}
	prev := f.On(floatGround(f.Look), 0)
	st := f.Style(ui.Surface, 0)
	f.Fill(r, st)
	switch {
	case f.Look.Framed():
		drawFrame(f, r)
		f.Float()
	case shadow:
		floatLips(f, r, f.Buf.Tab.StyleOf(st).Bg, solid)
		f.Shadow(r)
	default:
		floatLips(f, r, f.Buf.Tab.StyleOf(st).Bg, solid)
		f.Float()
	}
	f.Clip(r)
	return prev
}

func panel(f *ui.Frame, r cell.Rect) ui.Ctx {
	if f.Flat() {
		return Card(f, r, token.Overlay)
	}
	prev := f.On(floatGround(f.Look), 0)
	st := f.Style(ui.Surface, 0)
	f.Fill(r, st)
	if f.Look.Framed() {
		drawFrame(f, r)
	} else {
		floatLips(f, r, f.Buf.Tab.StyleOf(st).Bg, false)
	}
	return prev
}

// LookGround is the ground a floating part draws on in look l: the overlay
// level for the zero look, else the ground l.Surface steps up the ramp, or
// the sunken well for a negative lift.
func LookGround(l token.Look) token.Ground {
	if l == (token.Look{}) {
		return token.Overlay
	}
	switch {
	case l.Surface < 0:
		return token.Sunken
	case l.Surface == 0:
		return token.Canvas
	case l.Surface == 1:
		return token.Surface
	case l.Surface == 2:
		return token.Raised
	}
	return token.Overlay
}

func floatGround(l token.Look) token.Ground {
	if l.Framed() {
		return LookGround(l)
	}
	return token.Overlay
}

func lookRule(f *ui.Frame) (rune, bool) {
	switch f.Look.Rule {
	case token.RuleBlank:
		return ' ', false
	case token.RuleDashed:
		if f.Glyph.Rule < 0x80 {
			return f.Glyph.Rule, true
		}
		return '╌', true
	}
	return f.Glyph.Rule, true
}

// LipBelow extends a surface into the top half of the row below it.
func LipBelow(f *ui.Frame, r cell.Rect, fill cell.Color) {
	y := r.Y + r.H
	if y < 0 || y >= f.Buf.H {
		return
	}
	x0, x1 := max(r.X, 0), min(r.X+r.W, f.Buf.W)
	if x0 >= x1 {
		return
	}
	b := f.Buf
	tab := b.Tab
	drow := b.Row(y)
	if x0 > 0 && drow[x0].Width == 0 {
		drow[x0-1] = cell.BlankStyle(drow[x0-1].Style)
	}
	g := uint32(f.Glyph.LipBottom)
	var lastUnder cell.Color
	var lastID uint16
	hasLast := false
	for x := x0; x < x1; x++ {
		under := tab.StyleOf(drow[x].Style).Bg
		if !hasLast || under != lastUnder {
			lastUnder = under
			lastID = tab.Style(cell.Style{Fg: fill, Bg: under})
			hasLast = true
		}
		drow[x] = cell.Cell{Rune: g, Width: 1, Style: lastID}
	}
	if x1 < b.W && drow[x1].Width == 0 {
		drow[x1] = cell.BlankStyle(drow[x1].Style)
	}
	b.Dirty[y>>6] |= 1 << (uint(y) & 63)
}

func floatLips(f *ui.Frame, r cell.Rect, fill cell.Color, solid bool) {
	b := f.Buf
	tab := b.Tab
	x0, x1 := max(r.X, 0), min(r.X+r.W, b.W)
	if x0 >= x1 {
		return
	}
	top, bot := f.Glyph.LipTop, f.Glyph.LipBottom
	var lastUnder cell.Color
	var lastID uint16
	hasLast := false
	for _, e := range [2]struct {
		y int
		g rune
	}{{r.Y - 1, top}, {r.Y + r.H, bot}} {
		if e.y < 0 || e.y >= b.H {
			continue
		}
		if solid && glyphsIn(b, e.y, x0, x1) {
			st := tab.Style(cell.Style{Bg: fill})
			b.Fill(cell.Rect{X: x0, Y: e.y, W: x1 - x0, H: 1}, cell.Cell{Rune: ' ', Width: 1, Style: st})
			continue
		}
		drow := b.Row(e.y)
		if x0 > 0 && drow[x0].Width == 0 {
			drow[x0-1] = cell.BlankStyle(drow[x0-1].Style)
		}
		g := uint32(e.g)
		for x := x0; x < x1; x++ {
			under := tab.StyleOf(drow[x].Style).Bg
			if !hasLast || under != lastUnder {
				lastUnder = under
				lastID = tab.Style(cell.Style{Fg: fill, Bg: under})
				hasLast = true
			}
			drow[x] = cell.Cell{Rune: g, Width: 1, Style: lastID}
		}
		if x1 < b.W && drow[x1].Width == 0 {
			drow[x1] = cell.BlankStyle(drow[x1].Style)
		}
		b.Dirty[e.y>>6] |= 1 << (uint(e.y) & 63)
	}
}

func glyphsIn(b *cell.Buffer, y, x0, x1 int) bool {
	for _, c := range b.Row(y)[x0:max(x0, x1)] {
		if c.Rune != ' ' && c.Rune != 0 {
			return true
		}
	}
	return false
}

func cursorState(f *ui.Frame) token.State {
	if f.Flat() {
		return token.Selected
	}
	return token.Hover
}

func itemRow(f *ui.Frame, x, y, w int, st token.State) {
	if f.Flat() {
		x, w = x+1, w-2
	}
	f.Fill(cell.Rect{X: x, Y: y, W: w, H: 1}, f.Style(overlayRow, st))
	if st&token.Selected == 0 || st&token.Focused == 0 {
		return
	}
	switch f.Look.Select {
	case token.SelectFill, token.SelectText:
	case token.SelectPill:
		pillEnds(f, x, y, w, st)
	default:
		f.Set(x, y, f.Glyph.Bar, f.Style(overlayBar, st))
	}
}

func pillEnds(f *ui.Frame, x, y, w int, st token.State) {
	if f.Flat() || w < 3 || f.Glyph.CapL == ' ' {
		return
	}
	row := f.Buf.Tab.StyleOf(f.Style(overlayRow, st))
	cap := row
	cap.Fg, cap.Bg, cap.Attrs = row.Bg, f.Buf.Tab.StyleOf(f.Style(ui.Surface, 0)).Bg, 0
	s := f.Buf.Tab.Style(cap)
	f.Set(x, y, f.Glyph.CapL, s)
	f.Set(x+w-1, y, f.Glyph.CapR, s)
}

func focusRing(f *ui.Frame, r cell.Rect) {
	ring := f.Buf.Tab.StyleOf(f.Style(ringSlot, 0)).Fg
	for x := r.X; x < r.X+r.W && x < f.Buf.W; x++ {
		c := f.Buf.At(x, r.Y)
		st := f.Buf.Tab.StyleOf(c.Style)
		st.Underline = cell.SingleUnderline
		if !f.Flat() {
			st.Ul = ring
		}
		c.Style = f.Buf.Tab.Style(st)
		f.Buf.Set(x, r.Y, c)
	}
}

func down(g token.Ground) token.Ground {
	switch g {
	case token.Canvas, token.Sunken:
		return token.Sunken
	case token.Surface:
		return token.Canvas
	}
	return g - 1
}

func unsafeString(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return unsafe.String(&b[0], len(b))
}

type fader struct {
	l  ui.Layer
	on bool
}

func (fd *fader) begin(f *ui.Frame, r cell.Rect, alpha float64) bool {
	fd.on = alpha < 1
	if fd.on {
		fd.l = f.Layer(r)
	}
	return fd.on
}

func (fd *fader) end(f *ui.Frame, alpha float64) {
	if fd.on {
		f.Blend(fd.l, alpha)
	}
}

func blend(f *ui.Frame, a, b cell.Color, t float64, def token.RGB) cell.Color {
	ra, rb := rgbOf(a, def), rgbOf(b, def)
	m := token.Mix(ra, rb, t)
	if f.Theme.Depth() == token.Color256 {
		return cell.Index(token.To256(m))
	}
	return cell.RGB(m.R, m.G, m.B)
}

var (
	kindRGB   = uint32(cell.RGB(0, 0, 0)) >> 24
	kindIndex = uint32(cell.Index(0)) >> 24
	kindANSI  = uint32(cell.ANSI(0)) >> 24
)

func rgbOf(c cell.Color, def token.RGB) token.RGB {
	v := uint32(c)
	switch {
	case c.IsDefault():
		return def
	case v>>24 == kindRGB:
		return token.RGB{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}
	case v>>24 == kindIndex, v>>24 == kindANSI:
		return token.XTerm[uint8(v)]
	}
	return def
}
