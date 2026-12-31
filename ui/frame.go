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
	nGround      = 5
	nState       = 32
	styleFastLen = 256
)

type styleCacheEntry struct {
	key uint32
	val uint32
}

// Ctx is where a part draws: the ground of its container, the state the
// container passes down, such as a selected row, and the clip.
type Ctx struct {
	G token.Ground
	S token.State

	clip cell.Rect
	cut  cell.Rect
	box  int
	set  bool
}

// Box is a rect a part clipped its drawing to, such as a card. Parent is
// the index of the box it sits in, or -1. Layer counts the floating things
// drawn before it: boxes on one layer sit side by side, a later layer sits
// on top.
type Box struct {
	Rect   cell.Rect
	Parent int
	Layer  int
}

// Spill is a cell a part tried to draw outside its clip, or a box that does
// not fit in the box it sits in. Box is the index of the clip, or -1 for the
// frame.
type Spill struct {
	X, Y int
	Box  int
}

const maxSpills = 64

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
	// Look is the shape of floating parts: edge, title, padding, selection,
	// group breaks and key hints. The zero Look draws the kit's own shape.
	Look token.Look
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
	// Shared says that Buf belongs to a host that draws into it first, so
	// Begin neither resets its style table nor clears it.
	Shared bool
	// Reporter takes what parts report for agents. Nil turns reports off.
	Reporter Reporter
	// Seen is the Agent number of the last agent event the model took. A
	// host sets it, so an agent knows which frame follows its step.
	Seen uint64
	// HostCursor reports that the host shows the terminal cursor a part
	// asks for with Cursor. Text fields in CursorAuto then use it for their
	// caret. The Bubble Tea host sets it.
	HostCursor bool
	// Graphics is how the host shows pictures. CellW and CellH are the size
	// of a cell in pixels, 0 when the host does not know.
	Graphics     Graphics
	CellW, CellH int

	cursorX, cursorY int
	cursorOn         bool
	cursorStyle      CursorStyle

	clip   cell.Rect
	cut    cell.Rect
	box    int
	layer  int
	boxes  []Box
	spills []Spill
	nspill int

	pictures []Picture
	kept     map[Resident]uint64
	seq      uint64

	theme     *token.Fitted
	gen       uint32
	slotGen   uint32
	styleFast *[styleFastLen]styleCacheEntry
	cache     map[uint64]uint16
	scrim     []uint16
	shade     []uint16
	fade      [8][]uint16
	fadeK     int
	dims      [dimSteps + 1][]uint16
	lips      map[lipKey]uint16
	lipFast   [nGround][nGround]uint32
	blends    map[blendKey]uint16
	under     []cell.Cell
	inkRGB    token.RGB
	ground    token.RGB
}

// NewFrame makes a frame of w by h cells for theme t, with its own table
// and hit map.
// StyleBudget is the number of styles a frame keeps in its table before
// Begin resets it. A screen of pictures in true colour holds about two
// styles per cell.
const StyleBudget = 1 << 14

func NewFrame(w, h int, t *token.Fitted) *Frame {
	f := &Frame{Buf: cell.NewBuffer(w, h, nil), Theme: t, Hits: &hit.Map{}, Glyph: &NerdGlyphs, Motion: motion.Full}
	f.Hits.Begin(w, h)
	return f
}

// Begin starts a draw at now: it resets the context, the hit map and the
// clock. It does not clear the buffer; a draw that does not cover every
// cell clears it first. When the style table is full or holds more than
// StyleBudget styles, Begin resets it and clears the buffer, so a stream of
// pictures with many colours keeps its colours and a bounded table.
func (f *Frame) Begin(now time.Time) {
	if t := f.Buf.Tab; !f.Shared && (t.Full() || t.Styles() > StyleBudget) {
		t.Reset()
		f.Buf.Clear()
	}
	f.Now = now
	f.G, f.S = token.Canvas, 0
	f.cursorOn, f.cursorStyle = false, CursorStyle{}
	if f.Hits != nil {
		f.Hits.Begin(f.Buf.W, f.Buf.H)
	}
	f.Clock.Begin(now)
	f.clip, f.cut, f.box, f.layer = f.Rect(), cell.Rect{}, -1, 0
	f.boxes, f.spills, f.nspill = f.boxes[:0], f.spills[:0], 0
	clear(f.pictures)
	f.pictures = f.pictures[:0]
	f.under = f.under[:0]
	f.seq++
	f.sync()
}

// Clip limits drawing to r, inside the current clip, and returns the
// context to put back with Restore. Cells drawn outside it are dropped and
// counted as spills, and so is the part of r outside the current clip. The
// frame keeps r as a box, for tests that check a layout.
func (f *Frame) Clip(r cell.Rect) Ctx {
	prev := f.ctx()
	f.spillRect(r)
	f.boxes = append(f.boxes, Box{Rect: r, Parent: f.box, Layer: f.layer})
	f.box = len(f.boxes) - 1
	f.clip = r.Intersect(f.clip)
	return prev
}

// Cut limits drawing to r like Clip, for a scrolled view whose content
// runs past its edges on purpose. Cells that fall outside r do not count as
// spills. Cells inside r that leave a box drawn in it still count.
func (f *Frame) Cut(r cell.Rect) Ctx {
	prev := f.Clip(r)
	f.cut = f.clip
	if f.cut.Empty() {
		f.cut = hiddenCut
	}
	return prev
}

var hiddenCut = cell.Rect{X: -1 << 30, Y: -1 << 30, W: 1, H: 1}

// ClipRect is the current clip.
func (f *Frame) ClipRect() cell.Rect { return f.clip }

// Float marks what draws next as floating over what came before, such as
// a menu or a dialog. Its boxes go on a new layer.
func (f *Frame) Float() { f.layer++ }

// Boxes are the boxes of this draw, in drawing order.
func (f *Frame) Boxes() []Box { return f.boxes }

// Spills are the first cells of this draw that fell outside their clip, at
// most 64, and the count of all of them.
func (f *Frame) Spills() ([]Spill, int) { return f.spills, f.nspill }

func (f *Frame) spillRect(r cell.Rect) {
	if !f.cut.Empty() {
		r = r.Intersect(f.cut)
	}
	if !r.Empty() && r.Intersect(f.clip) != r {
		f.spill(r.X, r.Y)
	}
}

func (f *Frame) spill(x, y int) {
	c := f.cut
	if !c.Empty() && (x < c.X || y < c.Y || x >= c.X+c.W || y >= c.Y+c.H) {
		return
	}
	f.nspill++
	if len(f.spills) < maxSpills {
		f.spills = append(f.spills, Spill{X: x, Y: y, Box: f.box})
	}
}

func (f *Frame) inClip(x, y int) bool {
	c := f.clip
	return x >= c.X && y >= c.Y && x < c.X+c.W && y < c.Y+c.H
}

func (f *Frame) ctx() Ctx {
	return Ctx{G: f.G, S: f.S, clip: f.clip, cut: f.cut, box: f.box, set: true}
}

// End finishes a draw. It reports when the next frame is due, with the
// clock generation to tag the tick with, or ok false when nothing moves.
// It releases what the draw before kept and this one did not.
func (f *Frame) End() (at time.Time, gen uint64, ok bool) {
	if len(f.kept) > 0 {
		f.sweep()
	}
	return f.Clock.End()
}

// Wake asks for a frame at at. Anything that moves calls it while drawing.
func (f *Frame) Wake(at time.Time) { f.Clock.Wake(at) }

// Hovered reports whether region id is under the pointer.
func (f *Frame) Hovered(id hit.ID) bool { return id != 0 && f.Hover == id }

// Focused reports whether region id has keyboard focus.
func (f *Frame) Focused(id hit.ID) bool { return id != 0 && f.Focus == id }

// Cursor asks the host to place the terminal cursor at x, y after the draw,
// for a text caret and input methods.
func (f *Frame) Cursor(x, y int) { f.CursorStyled(x, y, CursorStyle{}) }

// CursorStyled is Cursor with a shape and a blink for the terminal cursor.
func (f *Frame) CursorStyled(x, y int, s CursorStyle) {
	f.cursorX, f.cursorY, f.cursorOn, f.cursorStyle = x, y, true, s
}

// CursorAt is the cursor a part asked for in this draw.
func (f *Frame) CursorAt() (x, y int, ok bool) { return f.cursorX, f.cursorY, f.cursorOn }

// CursorStyleAt is the style of the cursor a part asked for in this draw.
func (f *Frame) CursorStyleAt() CursorStyle { return f.cursorStyle }

// On sets the context to ground g and state st, and returns the context to
// put back with Restore.
func (f *Frame) On(g token.Ground, st token.State) Ctx {
	prev := f.ctx()
	f.G, f.S = g, st
	return prev
}

// Restore puts back a context that On or Clip returned.
func (f *Frame) Restore(c Ctx) {
	f.G, f.S = c.G, c.S
	if c.set {
		f.clip, f.cut, f.box = c.clip, c.cut, c.box
	}
}

// Region adds a hit region, cut to the clip, when the frame has a hit map.
func (f *Frame) Region(r hit.Region) {
	if f.Hits != nil {
		if r.Kind != hit.Scope {
			r.Rect = r.Rect.Intersect(f.clip)
		}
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
	if f.styleFast != nil {
		*f.styleFast = [styleFastLen]styleCacheEntry{}
	}
	clear(f.cache)
	clear(f.scrim)
	clear(f.shade)
	for i := range f.fade {
		clear(f.fade[i])
	}
	for i := range f.dims {
		clear(f.dims[i])
	}
	clear(f.lips)
	f.lipFast = [nGround][nGround]uint32{}
	clear(f.blends)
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
	if f.theme == f.Theme && f.gen == f.Buf.Tab.Gen() && f.styleFast != nil && uint(g) < nGround && uint(s) < 1<<24 {
		key := uint32(s)<<8 | uint32(g)<<5 | uint32(st)&(nState-1)
		if e := f.styleFast[(key*0x9e3779b1)>>24]; e.key == key && e.val != 0 {
			return uint16(e.val - 1)
		}
	}
	return f.styleSlow(s, g, st)
}

func (f *Frame) styleSlow(s Slot, g token.Ground, st token.State) uint16 {
	if f.theme != f.Theme || f.gen != f.Buf.Tab.Gen() {
		f.sync()
	}
	gi, si := int(g)%nGround, int(st)%nState
	full := uint64(s)<<8 | uint64(gi)<<5 | uint64(si)
	id, ok := f.cache[full]
	if !ok {
		if f.cache == nil {
			f.cache = make(map[uint64]uint16, 64)
		}
		id = f.Buf.Tab.Style(f.resolve(s, token.Ground(gi), token.State(si)))
		f.cache[full] = id
	}
	if uint(s) < 1<<24 {
		if f.styleFast == nil {
			f.styleFast = new([styleFastLen]styleCacheEntry)
		}
		key := uint32(full)
		f.styleFast[(key*0x9e3779b1)>>24] = styleCacheEntry{key: key, val: uint32(id) + 1}
	}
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

// Well is the ground of a well sunk into g, such as a field. It is one
// level down where that level reads apart from g, and one level up where a
// theme gives the two the same colour, so the well never vanishes.
func (f *Frame) Well(g token.Ground) token.Ground {
	d := down(g)
	if f.Flat() || f.Theme.Distinct(f.Theme.Fill(d, 0).Bg, f.Theme.Fill(g, 0).Bg) {
		return d
	}
	if g == token.Canvas || g == token.Sunken {
		return token.Surface
	}
	if g < token.Overlay {
		return g + 1
	}
	for d > token.Canvas {
		if d = down(d); f.Theme.Distinct(f.Theme.Fill(d, 0).Bg, f.Theme.Fill(g, 0).Bg) {
			break
		}
	}
	return d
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
		out := cell.Style{Attrs: sp.Attrs | cell.Reverse}
		if sp.Bg == Text && tone != Neutral {
			out.Fg = cell.Color(t.Family(families[tone], g, st).Text.Color)
		}
		return out
	}
	if f.Flat() && sp.Bg == Solid && tone != Neutral {
		return cell.Style{Fg: cell.Color(t.Family(families[tone], g, st).Solid), Attrs: sp.Attrs | cell.Reverse, Underline: sp.Line}
	}
	bg, bgState, ramp := g, st, true
	switch sp.Bg {
	case Rest:
		bgState = 0
	case Down:
		bg, bgState = f.Well(g), 0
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
	case Text, Mark:
		if tone == Neutral {
			pen = t.Ink(bg, bgState).Fg
		} else {
			pen = t.Family(families[tone], bg, bgState).Text
		}
		if sp.Fg == Mark {
			pen.Attrs = 0
			if tone != Neutral && pen.Color == token.Default && t.Fill(bg, bgState).Attrs&token.Reverse == 0 {
				pen.Color = t.Family(families[tone], bg, bgState).Solid
			}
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

func (f *Frame) color(r Ref, g token.Ground, st token.State, tone Tone) token.Color {
	t := f.Theme
	switch r {
	case Fill:
		return t.Fill(g, st).Bg
	case Rest:
		return t.Fill(g, 0).Bg
	case Down:
		return t.Fill(f.Well(g), 0).Bg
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

func narrow(r rune) bool {
	switch {
	case r < 0x1100:
		return true
	case r >= 0x2000 && r < 0x2600, r >= 0x27c0 && r < 0x2b00:
		return true
	case r >= 0xe000 && r < 0xf900, r >= 0xf0000:
		return true
	}
	return false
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

// Set writes rune r at x, y in style st. A cell outside the clip is
// dropped.
func (f *Frame) Set(x, y int, r rune, st uint16) {
	if !f.inClip(x, y) {
		f.spill(x, y)
		return
	}
	w := 1
	if !narrow(r) {
		var buf [4]byte
		b := appendRune(buf[:0], r)
		w = max(cellstr.ClusterWidth(unsafe.String(&b[0], len(b))), 1)
	}
	f.Buf.Set(x, y, cell.Cell{Rune: uint32(r), Style: st, Width: uint8(w)}) // #nosec G115 -- a rune is positive, a width is 1 or 2.
}

// Fill paints r with blanks in style st, inside the clip.
func (f *Frame) Fill(r cell.Rect, st uint16) {
	c := r.Intersect(f.clip)
	if c != r {
		f.spillRect(r)
	}
	f.Buf.Fill(c, cell.BlankStyle(st))
}

// FillSlot paints r with blanks in slot s at the current context.
func (f *Frame) FillSlot(r cell.Rect, s Slot, st token.State) {
	f.Fill(r, f.Style(s, st))
}

// Text writes s from x, y in style st, at most max cells wide, and returns
// the cells written. Widths come from cellstr. A wide character that does
// not fit is left out.
func (f *Frame) Text(x, y int, s string, st uint16, max int) int {
	b := f.Buf
	if max <= 0 || s == "" {
		return 0
	}
	c := f.clip
	if y < c.Y || y >= c.Y+c.H {
		f.spill(x, y)
		return 0
	}
	limit := x + max
	end := min(limit, c.X+c.W)
	start := x
	if x >= end && end < limit {
		f.spill(x, y)
	}
	for len(s) > 0 && x < end {
		if n := cellstr.PrintableASCII(s); n > 0 {
			if n > end-x {
				if end < limit {
					f.spill(end, y)
				}
				n = end - x
			}
			if x >= c.X {
				b.SetString(x, y, s[:n], st)
			} else {
				skip := min(c.X-x, n)
				for i := range skip {
					f.spill(x+i, y)
				}
				if skip < n {
					b.SetString(c.X, y, s[skip:n], st)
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
			if x+w <= limit {
				f.spill(x, y)
			}
			break
		}
		if x >= c.X {
			b.Set(x, y, f.textCell(g, w, st))
		} else {
			f.spill(x, y)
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
	if len(s) <= max || cellstr.Width(s) <= max {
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
