// Package ui is the core of the tuios/ui component kit: the frame every
// component draws into, input events, the intents components return, and
// style slots resolved against a fitted theme.
//
// Components draw cells into a retained buffer, immediately, each time the
// model changes. A component never names a colour: it asks the frame for a
// slot in a state and gets a style id. Ids are resolved once per theme and
// kept, so a warm frame does not allocate.
package ui

import (
	"time"
	"unicode/utf8"
	"unsafe"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

const (
	nGround = 5
	nState  = 32
)

// Ctx is where a part draws: the ground of its container and the state the
// container passes down, such as a selected row.
type Ctx struct {
	G token.Ground
	S token.State
}

// Frame is one draw: the buffer, the fitted theme, the hit map, the time
// and the motion level. A host keeps one Frame and calls Begin before each
// draw, so the style caches stay warm.
type Frame struct {
	Buf    *cell.Buffer
	Theme  *token.Fitted
	Hits   *hit.Map
	Now    time.Time
	Motion motion.Level
	Glyph  *Glyphs
	// G and S are the current context. A container sets them with On while
	// its children draw, and puts them back with Restore.
	G token.Ground
	S token.State
	// Hover is the region under the pointer, from the last frame's map.
	Hover hit.ID
	// Focus is the focused region. A host sets it from its focus order.
	Focus hit.ID
	// Clock collects the deadlines of everything that moves in this draw.
	Clock motion.Clock

	cursorX, cursorY int
	cursorOn         bool

	theme   *token.Fitted
	gen     uint32
	slotGen uint32
	cache   []*[nGround][nState]uint32
	scrim   []uint16
	shade   []uint16
	fade    [8][]uint16
	fadeK   int
	lips    map[lipKey]uint16
	inkRGB  token.RGB
	ground  token.RGB
}

// NewFrame makes a frame of w by h cells for theme t, with its own table
// and hit map.
func NewFrame(w, h int, t *token.Fitted) *Frame {
	f := &Frame{Buf: cell.NewBuffer(w, h, nil), Theme: t, Hits: &hit.Map{}, Glyph: &NerdGlyphs, Motion: motion.Full}
	f.Hits.Begin(w, h)
	return f
}

// Begin starts a draw at now: it resets the context, the hit map and the
// clock. It does not clear the buffer; a draw that does not cover every
// cell clears it first.
func (f *Frame) Begin(now time.Time) {
	f.Now = now
	f.G, f.S = token.Canvas, 0
	f.cursorOn = false
	if f.Hits != nil {
		f.Hits.Begin(f.Buf.W, f.Buf.H)
	}
	f.Clock.Begin(now)
	f.sync()
}

// End finishes a draw. It reports when the next frame is due, with the
// clock generation to tag the tick with, or ok false when nothing moves.
func (f *Frame) End() (at time.Time, gen uint64, ok bool) { return f.Clock.End() }

// Wake asks for a frame at at. Anything that moves calls it while drawing.
func (f *Frame) Wake(at time.Time) { f.Clock.Wake(at) }

// Hovered reports whether region id is under the pointer.
func (f *Frame) Hovered(id hit.ID) bool { return id != 0 && f.Hover == id }

// Focused reports whether region id has keyboard focus.
func (f *Frame) Focused(id hit.ID) bool { return id != 0 && f.Focus == id }

// Cursor asks the host to place the terminal cursor at x, y after the draw,
// for a text caret and input methods.
func (f *Frame) Cursor(x, y int) { f.cursorX, f.cursorY, f.cursorOn = x, y, true }

// CursorAt is the cursor a part asked for in this draw.
func (f *Frame) CursorAt() (x, y int, ok bool) { return f.cursorX, f.cursorY, f.cursorOn }

// On sets the context to ground g and state st, and returns the context to
// put back with Restore.
func (f *Frame) On(g token.Ground, st token.State) Ctx {
	prev := Ctx{f.G, f.S}
	f.G, f.S = g, st
	return prev
}

// Restore puts back a context On returned.
func (f *Frame) Restore(c Ctx) { f.G, f.S = c.G, c.S }

// Region adds a hit region, when the frame has a hit map.
func (f *Frame) Region(r hit.Region) {
	if f.Hits != nil {
		f.Hits.Add(r)
	}
}

// Rect is the whole frame.
func (f *Frame) Rect() cell.Rect { return cell.Rect{W: f.Buf.W, H: f.Buf.H} }

// Depth is the colour depth of the theme.
func (f *Frame) Depth() token.Depth { return f.Theme.Depth() }

// Flat reports whether the theme has no fills, at 16 colours and below.
// Parts draw frames there instead of surfaces.
func (f *Frame) Flat() bool { return f.Theme.Depth() >= token.Color16 }

func (f *Frame) sync() {
	g := f.Buf.Tab.Gen()
	sg := slotGen.Load()
	if f.theme == f.Theme && f.gen == g && f.slotGen == sg {
		return
	}
	f.theme, f.gen, f.slotGen = f.Theme, g, sg
	for _, c := range f.cache {
		if c != nil {
			*c = [nGround][nState]uint32{}
		}
	}
	clear(f.scrim)
	clear(f.shade)
	for i := range f.fade {
		clear(f.fade[i])
	}
	clear(f.lips)
	f.inkRGB = f.Theme.Shown(f.Theme.Ink(token.Canvas, 0).Fg.Color)
	f.ground = f.Theme.Shown(token.Default)
}

// Style is the style id of slot s in state st, on the current context. The
// state that counts is the context state combined with st.
func (f *Frame) Style(s Slot, st token.State) uint16 {
	return f.StyleOn(s, f.G, f.S|st)
}

// StyleOn is Style on ground g in state st, ignoring the context.
func (f *Frame) StyleOn(s Slot, g token.Ground, st token.State) uint16 {
	if f.theme != f.Theme || f.gen != f.Buf.Tab.Gen() {
		f.sync()
	}
	i := int(s)
	if i >= len(f.cache) {
		f.cache = append(f.cache, make([]*[nGround][nState]uint32, i+1-len(f.cache))...)
	}
	c := f.cache[i]
	if c == nil {
		c = new([nGround][nState]uint32)
		f.cache[i] = c
	}
	gi, si := int(g)%nGround, int(st)%nState
	if v := c[gi][si]; v != 0 {
		return uint16(v - 1) // #nosec G115 -- a style id plus one.
	}
	id := f.Buf.Tab.Style(f.resolve(s, token.Ground(gi), token.State(si))) // #nosec G115 -- gi and si are in range.
	c[gi][si] = uint32(id) + 1
	return id
}

func up(g token.Ground) token.Ground {
	switch g {
	case token.Sunken:
		return token.Canvas
	case token.Canvas:
		return token.Surface
	case token.Overlay:
		return token.Overlay
	}
	return g + 1
}

func down(g token.Ground) token.Ground {
	switch g {
	case token.Canvas:
		return token.Sunken
	case token.Sunken:
		return token.Sunken
	case token.Surface:
		return token.Canvas
	}
	return g - 1
}

var families = [...]token.Family{Accent: token.Accent, Success: token.Success, Warning: token.Warning, Danger: token.Danger, Info: token.Info}

func (f *Frame) resolve(s Slot, g token.Ground, st token.State) cell.Style {
	sp := specOf(s)
	tone := sp.Tone
	if t, ok := s.tone(); ok {
		tone = t
	}
	t := f.Theme
	if f.Flat() && isInk(sp.Bg) {
		// An inverted part (ink as the ground, such as a tooltip) has no
		// fills to invert at 16 colours: it becomes reverse video.
		out := cell.Style{Attrs: sp.Attrs | cell.Reverse}
		if sp.Bg == Text && tone != Neutral {
			out.Fg = cell.Color(t.Family(families[tone], g, st).Text.Color)
		}
		return out
	}
	bg, bgState, ramp := g, st, true
	switch sp.Bg {
	case Rest:
		bgState = 0
	case Down:
		bg, bgState = down(g), 0
	case Up:
		bg = up(g)
	case Step:
		bgState = st | token.Pressed
	case Default, Fill:
	default:
		ramp = false
	}
	var out cell.Style
	var bgColor token.Color
	switch {
	case sp.Bg == Default:
	case ramp:
		fill := t.Fill(bg, bgState)
		bgColor = fill.Bg
		out.Attrs |= attrs(fill.Attrs)
		if fill.Attrs&token.Underline != 0 {
			out.Underline = cell.SingleUnderline
		}
	default:
		bgColor = f.color(sp.Bg, g, st, tone)
	}
	out.Bg = cell.Color(bgColor)
	var pen token.Pen
	switch sp.Fg {
	case Ink, Muted, Faint:
		var in token.Inks
		switch {
		case ramp:
			in = t.Ink(bg, bgState)
		case sp.Bg == Solid && tone != Neutral:
			c := t.Family(families[tone], g, st).OnSolid
			in = token.Inks{Fg: token.Pen{Color: c}, Muted: token.Pen{Color: c}, Faint: token.Pen{Color: c}}
		default:
			in = t.On(t.Shown(bgColor))
		}
		switch sp.Fg {
		case Ink:
			pen = in.Fg
		case Muted:
			pen = in.Muted
		default:
			pen = in.Faint
		}
	case Text:
		if tone == Neutral {
			pen = t.Ink(bg, bgState).Fg
		} else {
			pen = t.Family(families[tone], bg, bgState).Text
		}
	default:
		pen = token.Pen{Color: f.color(sp.Fg, g, st, tone)}
	}
	out.Fg = cell.Color(pen.Color)
	out.Attrs |= attrs(pen.Attrs) | sp.Attrs
	if pen.Attrs&token.Underline != 0 || sp.Line != 0 {
		out.Underline = max(sp.Line, cell.SingleUnderline)
	}
	return out
}

// color is a Ref as a plain colour, for a background or for a foreground
// that draws a shape in a ground's colour, such as a lip or a cap.
func (f *Frame) color(r Ref, g token.Ground, st token.State, tone Tone) token.Color {
	t := f.Theme
	switch r {
	case Fill:
		return t.Fill(g, st).Bg
	case Rest:
		return t.Fill(g, 0).Bg
	case Down:
		return t.Fill(down(g), 0).Bg
	case Up:
		return t.Fill(up(g), st).Bg
	case Step:
		return t.Fill(g, st|token.Pressed).Bg
	case Ink:
		return t.Ink(g, st).Fg.Color
	case Muted:
		return t.Ink(g, st).Muted.Color
	case Faint:
		return t.Ink(g, st).Faint.Color
	case Tint:
		if tone == Neutral {
			return t.Fill(g, st|token.Pressed).Bg
		}
		return t.Family(families[tone], g, st).Tint
	case Solid:
		if tone == Neutral {
			return t.Fill(g, st|token.Pressed).Bg
		}
		return t.Family(families[tone], g, st).Solid
	case OnSolid:
		if tone == Neutral {
			return t.Ink(g, st|token.Pressed).Fg.Color
		}
		return t.Family(families[tone], g, st).OnSolid
	case Text:
		if tone == Neutral {
			return t.Ink(g, st).Fg.Color
		}
		return t.Family(families[tone], g, st).Text.Color
	case Shadow:
		return t.Shadow()
	case Border:
		return t.Lines(g).Border
	case Strong:
		return t.Lines(g).Strong
	case Ring:
		return t.Lines(g).Ring
	}
	return token.Default
}

func isInk(r Ref) bool { return r == Ink || r == Muted || r == Faint || r == Text }

func attrs(a token.Attr) cell.Attr {
	var out cell.Attr
	if a&token.Bold != 0 {
		out |= cell.Bold
	}
	if a&token.Faint != 0 {
		out |= cell.Faint
	}
	if a&token.Italic != 0 {
		out |= cell.Italic
	}
	if a&token.Reverse != 0 {
		out |= cell.Reverse
	}
	return out
}

// Set writes rune r at x, y in style st.
func (f *Frame) Set(x, y int, r rune, st uint16) {
	w := 1
	if r >= 0x1100 {
		var buf [4]byte
		b := appendRune(buf[:0], r)
		w = max(cellstr.ClusterWidth(unsafe.String(&b[0], len(b))), 1)
	}
	f.Buf.Set(x, y, cell.Cell{Rune: uint32(r), Style: st, Width: uint8(w)}) // #nosec G115 -- a rune is positive, a width is 1 or 2.
}

// Fill paints r with blanks in style st.
func (f *Frame) Fill(r cell.Rect, st uint16) { f.Buf.Fill(r, cell.BlankStyle(st)) }

// FillSlot paints r with blanks in slot s at the current context.
func (f *Frame) FillSlot(r cell.Rect, s Slot, st token.State) {
	f.Buf.Fill(r, cell.BlankStyle(f.Style(s, st)))
}

// Text writes s from x, y in style st, at most max cells wide, and returns
// the cells written. Widths come from cellstr. A wide character that does
// not fit is left out.
func (f *Frame) Text(x, y int, s string, st uint16, max int) int {
	b := f.Buf
	if y < 0 || y >= b.H || max <= 0 {
		return 0
	}
	end := min(x+max, b.W)
	start := x
	for len(s) > 0 && x < end {
		if n := cellstr.PrintableASCII(s); n > 0 {
			n = min(n, end-x)
			for i := range n {
				if x+i >= 0 {
					b.Set(x+i, y, cell.Cell{Rune: uint32(s[i]), Style: st, Width: 1})
				}
			}
			x += n
			s = s[n:]
			continue
		}
		size, w, kind := cellstr.Next(s)
		g := s[:size]
		s = s[size:]
		if kind != cellstr.Text || w == 0 {
			continue
		}
		if x+w > end {
			break
		}
		if x >= 0 {
			b.Set(x, y, f.textCell(g, w, st))
		}
		x += w
	}
	return x - start
}

// TextCut writes s like Text and ends it with the ellipsis when it does not
// fit in max cells.
func (f *Frame) TextCut(x, y int, s string, st uint16, max int) int {
	if max <= 0 {
		return 0
	}
	if cellstr.Width(s) <= max {
		return f.Text(x, y, s, st, max)
	}
	n := f.Text(x, y, s, st, max-1)
	f.Set(x+n, y, f.Glyph.Ellipsis, st)
	return n + 1
}

// TextR writes s so that it ends just before column end, and returns its
// width.
func (f *Frame) TextR(end, y int, s string, st uint16) int {
	w := cellstr.Width(s)
	return f.Text(end-w, y, s, st, w)
}

// Width is the width of s in cells.
func Width(s string) int { return cellstr.Width(s) }

func (f *Frame) textCell(g string, w int, st uint16) cell.Cell {
	c := cell.Cell{Style: st, Width: uint8(w)} // #nosec G115 -- a width is 1 or 2.
	r, n := decodeRune(g)
	if n == len(g) && r >= 0 {
		c.Rune = uint32(r)
		return c
	}
	c.Rune = f.Buf.Tab.Cluster(g)
	c.Flags = cell.FlagCluster
	return c
}

func decodeRune(g string) (rune, int) {
	r, n := utf8.DecodeRuneInString(g)
	if r == utf8.RuneError && n <= 1 {
		return -1, len(g)
	}
	return r, n
}

func appendRune(b []byte, r rune) []byte {
	switch {
	case r < 0x80:
		return append(b, byte(r))
	case r < 0x800:
		return append(b, 0xc0|byte(r>>6), 0x80|byte(r)&0x3f)
	case r < 0x10000:
		return append(b, 0xe0|byte(r>>12), 0x80|byte(r>>6)&0x3f, 0x80|byte(r)&0x3f)
	}
	return append(b, 0xf0|byte(r>>18), 0x80|byte(r>>12)&0x3f, 0x80|byte(r>>6)&0x3f, 0x80|byte(r)&0x3f)
}
