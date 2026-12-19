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
	opened bool
	last   time.Time
}

func (o *Overlay) now() time.Time { return o.last }

// Open shows the overlay from now.
func (o *Overlay) Open(now time.Time) {
	if o.p.Dur == 0 {
		o.p.Dur = motion.Fast
		o.p.Ease = motion.OutCubic
	}
	o.opened = true
	o.p.Show(now)
}

// Close starts the exit motion. Visible stays true until it ends.
func (o *Overlay) Close(now time.Time) {
	o.opened = false
	o.p.Hide(now)
}

// IsOpen reports whether the overlay is open, or opening. It is false
// during the exit motion, so input goes back to the screen at once.
func (o *Overlay) IsOpen() bool { return o.opened }

// Visible reports whether the overlay draws anything at now.
func (o *Overlay) Visible(now time.Time) bool { return o.opened || o.p.Visible(now) }

func (o *Overlay) frame(f *ui.Frame) motion.Frame {
	o.last = f.Now
	if t, ok := o.p.Next(f.Now); ok {
		f.Wake(t)
	}
	if !o.p.Visible(f.Now) && o.opened {
		return motion.Frame{Pos: 1, Alpha: 1}
	}
	v := o.p.Value(f.Now)
	m := f.Motion.Mover(v)
	if f.Motion == motion.Full {
		m.Alpha = min(1, v*1.5)
	}
	return m
}

func rise(m motion.Frame) int {
	if m.Pos < 0.5 {
		return 1
	}
	return 0
}

func surface(f *ui.Frame, r cell.Rect) ui.Ctx {
	return raise(f, r, true)
}

func raise(f *ui.Frame, r cell.Rect, shadow bool) ui.Ctx {
	if f.Flat() {
		f.Float()
		return Card(f, r, token.Overlay)
	}
	prev := f.On(token.Overlay, 0)
	st := f.Style(ui.Surface, 0)
	f.Fill(r, st)
	floatLips(f, r, f.Buf.Tab.StyleOf(st).Bg)
	if shadow {
		f.Shadow(r)
	} else {
		f.Float()
	}
	f.Clip(r)
	return prev
}

func panel(f *ui.Frame, r cell.Rect) ui.Ctx {
	if f.Flat() {
		return Card(f, r, token.Overlay)
	}
	prev := f.On(token.Overlay, 0)
	st := f.Style(ui.Surface, 0)
	f.Fill(r, st)
	floatLips(f, r, f.Buf.Tab.StyleOf(st).Bg)
	return prev
}

func lipBelow(f *ui.Frame, r cell.Rect, fill cell.Color) {
	y := r.Y + r.H
	if y < 0 || y >= f.Buf.H {
		return
	}
	tab := f.Buf.Tab
	for x := max(r.X, 0); x < r.X+r.W && x < f.Buf.W; x++ {
		under := tab.StyleOf(f.Buf.At(x, y).Style).Bg
		f.Buf.Set(x, y, cell.Cell{Rune: uint32(f.Glyph.LipBottom), Width: 1, Style: tab.Style(cell.Style{Fg: fill, Bg: under})})
	}
}

func floatLips(f *ui.Frame, r cell.Rect, fill cell.Color) {
	tab := f.Buf.Tab
	top, bot := f.Glyph.LipTop, f.Glyph.LipBottom
	for _, e := range [2]struct {
		y int
		g rune
	}{{r.Y - 1, top}, {r.Y + r.H, bot}} {
		if e.y < 0 || e.y >= f.Buf.H {
			continue
		}
		for x := max(r.X, 0); x < r.X+r.W && x < f.Buf.W; x++ {
			under := tab.StyleOf(f.Buf.At(x, e.y).Style).Bg
			f.Buf.Set(x, e.y, cell.Cell{Rune: uint32(e.g), Width: 1, Style: tab.Style(cell.Style{Fg: fill, Bg: under})})
		}
	}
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
	if st&token.Selected != 0 && st&token.Focused != 0 {
		f.Set(x, y, f.Glyph.Bar, f.Style(overlayBar, st))
	}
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
	snap []cell.Cell
	r    cell.Rect
}

func (fd *fader) begin(f *ui.Frame, r cell.Rect, alpha float64) bool {
	fd.r = r.Intersect(cell.Rect{W: f.Buf.W, H: f.Buf.H})
	if alpha >= 1 || fd.r.Empty() || f.Theme.Depth() >= token.Color16 {
		fd.r = cell.Rect{}
		return false
	}
	fd.snap = fd.snap[:0]
	for y := fd.r.Y; y < fd.r.Y+fd.r.H; y++ {
		fd.snap = append(fd.snap, f.Buf.Row(y)[fd.r.X:fd.r.X+fd.r.W]...)
	}
	return true
}

func (fd *fader) end(f *ui.Frame, alpha float64) {
	if fd.r.Empty() {
		return
	}
	tab := f.Buf.Tab
	ink := f.Theme.Shown(f.Theme.Ink(token.Canvas, 0).Fg.Color)
	cv := f.Theme.Shown(f.Theme.Fill(token.Canvas, 0).Bg)
	i := 0
	for y := fd.r.Y; y < fd.r.Y+fd.r.H; y++ {
		row := f.Buf.Row(y)
		for x := fd.r.X; x < fd.r.X+fd.r.W; x++ {
			was, now := fd.snap[i], row[x]
			i++
			if was == now {
				continue
			}
			a, b := tab.StyleOf(was.Style), tab.StyleOf(now.Style)
			out := b
			out.Bg = blend(f, a.Bg, b.Bg, alpha, cv)
			if was.Rune == now.Rune && was.Width == now.Width && was.Flags == now.Flags {
				out.Fg = blend(f, a.Fg, b.Fg, alpha, ink)
			} else if alpha < 0.5 && !was.IsBlank() {
				out.Fg = blend(f, a.Fg, b.Bg, alpha*2, ink)
				now.Rune, now.Width, now.Flags = was.Rune, was.Width, was.Flags
			} else {
				out.Fg = blend(f, a.Bg, b.Fg, alpha, ink)
			}
			now.Style = tab.Style(out)
			row[x] = now
		}
		f.Buf.Touch(y)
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
