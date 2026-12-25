// Package chart draws tuios.dev/plot charts into a ui.Frame in kit colours.
//
// plot draws a chart into a grid of cells, each with a role such as
// "series1" or "mute". This package gives each role a colour from the
// frame's fitted theme, on the ground the chart sits on, so a chart in a
// card reads like the kit parts around it. Series take the theme's chart
// series, status roles take the status families, and fades and the heat
// ramp mix toward the ground at truecolor and 256 colours. At 16 colours
// on a dark theme, series take the bright slots and fade to the normal ones.
//
// Style ids are kept per frame and per ground, so a warm chart frame does
// not allocate.
package chart

import (
	"math"
	"sync"
	"sync/atomic"
	"unicode/utf8"
	"unsafe"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// Mode is the glyph set charts draw with on f: ASCII with the ASCII glyph
// set, else braille.
func Mode(f *ui.Frame) plot.Mode {
	if f.Glyph == &ui.ASCIIGlyphs {
		return plot.ASCII
	}
	return plot.Braille
}

// Draw paints g with its top left at x, y, on the frame's current ground.
// Blank cells keep what is under them.
func Draw(f *ui.Frame, x, y int, g *plot.Grid) {
	if g == nil || f == nil || f.Buf == nil {
		return
	}
	s := stylerOf(f)
	s.prepare()
	paintGrid(f.Buf, x, y, g, s)
}

func sameRole(a, b plot.Role) bool {
	return len(a) == len(b) && (unsafe.StringData(string(a)) == unsafe.StringData(string(b)) || a == b)
}

func paintGrid(b *cell.Buffer, x, y int, g *plot.Grid, s *styler) {
	if g == nil || b == nil || g.W <= 0 || g.H <= 0 {
		return
	}
	tab := b.Tab
	bw, bh := b.W, b.H
	gy0, gy1 := max(0, -y), min(g.H, bh-y)
	gx0, gx1 := max(0, -x), min(g.W, bw-x)
	if gy0 >= gy1 || gx0 >= gx1 {
		return
	}
	fast := &s.fast
	var lastFg, lastBg plot.Role
	var lastBold bool
	var lastSt uint16
	hasLast := false
	for gy := gy0; gy < gy1; gy++ {
		by := y + gy
		drow := b.Row(by)
		src := g.Cells[gy*g.W : (gy+1)*g.W]
		touched := false
		inRun := false
		for gx := gx0; gx < gx1; gx++ {
			c := &src[gx]
			if c.Width == 0 || (c.Text == "" && c.Bg == plot.None) {
				if inRun {
					if bx := x + gx; bx < bw && drow[bx].Width == 0 {
						drow[bx] = cell.BlankStyle(drow[bx].Style)
					}
					inRun = false
				}
				continue
			}
			bx := x + gx
			if bx+int(c.Width) > bw {
				if inRun {
					if bx < bw && drow[bx].Width == 0 {
						drow[bx] = cell.BlankStyle(drow[bx].Style)
					}
					inRun = false
				}
				continue
			}
			fg := c.Role
			if fg == plot.None {
				fg = plot.Fg
			}
			if !hasLast || c.Bold != lastBold || !sameRole(fg, lastFg) || !sameRole(c.Bg, lastBg) {
				e := &fast[fastSlot(fg, c.Bg, c.Bold)]
				if e.used && e.bold == c.Bold && sameRole(e.fg, fg) && sameRole(e.bg, c.Bg) {
					lastSt = e.id
				} else {
					lastSt = s.styleSlow(fg, c.Bg, c.Bold)
				}
				lastFg, lastBg, lastBold, hasLast = fg, c.Bg, c.Bold, true
			}
			out := cell.Cell{Rune: ' ', Style: lastSt, Width: c.Width}
			txt := c.Text
			switch len(txt) {
			case 0:
				out.Width = 1
			case 1:
				if txt[0] < utf8.RuneSelf {
					out.Rune = uint32(txt[0])
				} else {
					out.Rune = tab.Cluster(txt)
					out.Flags = cell.FlagCluster
				}
			case 3:
				b0, b1, b2 := txt[0], txt[1], txt[2]
				if b0 >= 0xe0 && b0 < 0xf0 && b1&0xc0 == 0x80 && b2&0xc0 == 0x80 {
					r := uint32(b0&0x0f)<<12 | uint32(b1&0x3f)<<6 | uint32(b2&0x3f)
					if r >= 0x0800 && (r < 0xd800 || r > 0xdfff) && r != utf8.RuneError {
						out.Rune = r
						break
					}
				}
				r, n := utf8.DecodeRuneInString(txt)
				if n == len(txt) && r != utf8.RuneError {
					out.Rune = uint32(r)
				} else {
					out.Rune = tab.Cluster(txt)
					out.Flags = cell.FlagCluster
				}
			default:
				r, n := utf8.DecodeRuneInString(txt)
				if n == len(txt) && r != utf8.RuneError {
					out.Rune = uint32(r)
				} else {
					out.Rune = tab.Cluster(txt)
					out.Flags = cell.FlagCluster
				}
			}
			if out.Width == 1 {
				if !inRun && bx > 0 && drow[bx].Width == 0 {
					drow[bx-1] = cell.BlankStyle(drow[bx-1].Style)
				}
				drow[bx] = out
				inRun = true
				touched = true
			} else {
				if inRun {
					if drow[bx].Width == 0 {
						drow[bx] = cell.BlankStyle(drow[bx].Style)
					}
					inRun = false
				}
				b.Set(bx, by, out)
			}
		}
		if inRun {
			if end := x + gx1; end < bw && drow[end].Width == 0 {
				drow[end] = cell.BlankStyle(drow[end].Style)
			}
		}
		if touched {
			b.Dirty[by>>6] |= 1 << (uint(by) & 63)
		}
	}
}

// Role is the plot role that draws tone t: Neutral is muted ink.
func Role(t ui.Tone) plot.Role {
	switch t {
	case ui.Accent:
		return plot.Accent
	case ui.Success:
		return plot.Success
	case ui.Warning:
		return plot.Warning
	case ui.Danger:
		return plot.Error
	case ui.Info:
		return plot.Info
	}
	return plot.Dim
}

var (
	sparkEighths = [8]rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	sparkASCII   = [8]rune{'_', '.', '-', '~', '=', '+', '*', '#'}
)

// Sparkline draws the last w values in eighth blocks, one value a cell,
// scaled from 0 so the largest value fills the cell, in tone. It is plot's
// sparkline, so a chart and a kit row draw the same marks.
func Sparkline(f *ui.Frame, x, y, w int, values []float64, tone ui.Tone) {
	if w <= 0 || len(values) == 0 || y < 0 || y >= f.Buf.H {
		return
	}
	if len(values) > w {
		values = values[len(values)-w:]
	}
	top := 0.0
	for _, v := range values {
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			top = max(top, v)
		}
	}
	if top <= 0 {
		top = 1
	}
	s := stylerOf(f)
	s.prepare()
	st := s.Style(Role(tone), plot.None, false)
	glyphs := &sparkEighths
	if Mode(f) == plot.ASCII {
		glyphs = &sparkASCII
	}
	b := f.Buf
	bw := b.W
	drow := b.Row(y)
	inv := 7.0 / top
	i0 := max(0, -x)
	i1 := min(len(values), bw-x)
	touched := false
	inRun := false
	for i := i0; i < i1; i++ {
		v := values[i]
		if math.IsNaN(v) || math.IsInf(v, 0) {
			if inRun {
				if bx := x + i; bx < bw && drow[bx].Width == 0 {
					drow[bx] = cell.BlankStyle(drow[bx].Style)
				}
				inRun = false
			}
			continue
		}
		bx := x + i
		u := v * inv
		if u < 0 {
			u = 0
		} else if u > 7 {
			u = 7
		}
		k := int(math.Round(u))
		if !inRun && bx > 0 && drow[bx].Width == 0 {
			drow[bx-1] = cell.BlankStyle(drow[bx-1].Style)
		}
		drow[bx] = cell.Cell{Rune: uint32(glyphs[k]), Style: st, Width: 1}
		inRun = true
		touched = true
	}
	if inRun {
		if end := x + i1; end < bw && drow[end].Width == 0 {
			drow[end] = cell.BlankStyle(drow[end].Style)
		}
	}
	if touched {
		b.Dirty[y>>6] |= 1 << (uint(y) & 63)
	}
}

type key struct {
	fg, bg plot.Role
	bold   bool
	g      token.Ground
	st     token.State
}

type fastEntry struct {
	fg, bg plot.Role
	bold   bool
	used   bool
	id     uint16
}

type styler struct {
	f        *ui.Frame
	theme    *token.Fitted
	gen      uint32
	g        token.Ground
	st       token.State
	fastOK   bool
	lastFg   plot.Role
	lastBg   plot.Role
	lastBold bool
	lastID   uint16
	lastOK   bool
	fast     [128]fastEntry
	ids      map[key]uint16
	grid     *plot.Grid
}

var (
	lastStyler atomic.Pointer[styler]
	mu         sync.Mutex
	stylers    [8]*styler
)

func stylerOf(f *ui.Frame) *styler {
	if s := lastStyler.Load(); s != nil && s.f == f {
		return s
	}
	mu.Lock()
	defer mu.Unlock()
	for i, s := range stylers {
		if s != nil && s.f == f {
			copy(stylers[1:i+1], stylers[:i])
			stylers[0] = s
			lastStyler.Store(s)
			return s
		}
	}
	s := &styler{f: f}
	copy(stylers[1:], stylers[:len(stylers)-1])
	stylers[0] = s
	lastStyler.Store(s)
	return s
}

func (s *styler) prepare() {
	f := s.f
	gen := f.Buf.Tab.Gen()
	if s.theme != f.Theme || s.gen != gen || s.ids == nil {
		s.theme, s.gen = f.Theme, gen
		if s.ids == nil {
			s.ids = make(map[key]uint16, 64)
		} else {
			clear(s.ids)
		}
		s.fastOK = false
	}
	if !s.fastOK || s.g != f.G || s.st != f.S {
		s.g, s.st = f.G, f.S
		clear(s.fast[:])
		s.lastOK = false
		s.fastOK = true
	}
}

func fastSlot(fg, bg plot.Role, bold bool) uint32 {
	var h uint32
	if n := len(fg); n > 0 {
		h = uint32(n)*31 ^ uint32(fg[0])*7 ^ uint32(fg[n-1])*13
		if n > 2 {
			h ^= uint32(fg[n-2]) * 29
		}
	}
	if n := len(bg); n > 0 {
		h = h*33 ^ uint32(n)*37 ^ uint32(bg[0])*11 ^ uint32(bg[n-1])*19
		if n > 2 {
			h ^= uint32(bg[n-2]) * 41
		}
	}
	if bold {
		h ^= 0x55
	}
	return h & 127
}

func (s *styler) Style(fg, bg plot.Role, bold bool) uint16 {
	if s.lastOK && s.lastBold == bold && sameRole(s.lastFg, fg) && sameRole(s.lastBg, bg) {
		return s.lastID
	}
	e := &s.fast[fastSlot(fg, bg, bold)]
	if e.used && e.bold == bold && sameRole(e.fg, fg) && sameRole(e.bg, bg) {
		s.lastFg, s.lastBg, s.lastBold, s.lastID, s.lastOK = fg, bg, bold, e.id, true
		return e.id
	}
	return s.styleSlow(fg, bg, bold)
}

func (s *styler) styleSlow(fg, bg plot.Role, bold bool) uint16 {
	f := s.f
	if !s.fastOK || s.theme != f.Theme || s.gen != f.Buf.Tab.Gen() || s.g != f.G || s.st != f.S {
		s.prepare()
	}
	k := key{fg, bg, bold, s.g, s.st}
	id, ok := s.ids[k]
	if !ok {
		t := f.Theme
		ground := t.Fill(s.g, s.st).Bg
		st := cell.Style{Fg: cell.Color(s.color(fg, ground)), Bg: cell.Color(ground)}
		if bg != plot.None {
			st.Bg = cell.Color(s.color(bg, ground))
		}
		if bold {
			st.Attrs |= cell.Bold
		}
		id = f.Buf.Tab.Style(st)
		s.ids[k] = id
	}
	s.fast[fastSlot(fg, bg, bold)] = fastEntry{fg: fg, bg: bg, bold: bold, used: true, id: id}
	s.lastFg, s.lastBg, s.lastBold, s.lastID, s.lastOK = fg, bg, bold, id, true
	return id
}

func (s *styler) color(r plot.Role, ground token.Color) token.Color {
	base, k := r.Faded()
	c := s.base(base, ground)
	if k == 0 {
		return c
	}
	t := s.f.Theme
	if t.Depth() >= token.Color16 {
		if c.Kind() == token.KindANSI && c.Index() >= 9 && c.Index() <= 14 {
			return token.ANSI(c.Index() - 8)
		}
		return c
	}
	shown, gr := t.Shown(c), t.Shown(ground)
	if t.Depth() == token.Color256 {
		return token.Indexed(tint256(shown, gr, k))
	}
	return token.Truecolor(token.Mix(shown, gr, fadeMix(k)))
}

func fadeMix(k int) float64 { return 0.2 * float64(k) }

func tint256(c, ground token.RGB, k int) uint8 {
	a := c.Lab()
	if a.Chroma() < tintChroma {
		return token.To256(token.Mix(c, ground, fadeMix(k)))
	}
	cubeOnce.Do(loadCube)
	hue, gl := a.Hue(), ground.Lab().L
	idx, far := uint8(0), math.Abs(a.L-gl)
	for j := 1; j <= k; j++ {
		mix := token.Mix(c, ground, fadeMix(j))
		n := nearestTint(mix.Lab(), hue)
		if n < 0 {
			if idx == 0 {
				return token.To256(mix)
			}
			break
		}
		if d := math.Abs(cube[n].L - gl); d <= far || idx == 0 {
			idx, far = uint8(16+n), d
		}
	}
	return idx
}

func nearestTint(v token.Lab, hue float64) int {
	most := v.Chroma() + tintChroma
	best, bd := -1, math.Inf(1)
	for i, e := range cube {
		if ch := e.Chroma(); ch < tintChroma || ch > most || hueGap(e.Hue(), hue) > tintHue {
			continue
		}
		if d := sq(e.L-v.L) + 4*(sq(e.A-v.A)+sq(e.B-v.B)); d < bd {
			best, bd = i, d
		}
	}
	return best
}

const (
	tintChroma = 0.03
	tintHue    = 30
)

var (
	cubeOnce sync.Once
	cube     [216]token.Lab
)

func loadCube() {
	for i := range cube {
		cube[i] = token.XTerm[16+i].Lab()
	}
}

func hueGap(a, b float64) float64 {
	d := math.Abs(a - b)
	return min(d, 360-d)
}

func sq(x float64) float64 { return x * x }

func (s *styler) base(r plot.Role, ground token.Color) token.Color {
	f := s.f
	t := f.Theme
	g, st := f.G, f.S
	switch r {
	case plot.None, plot.Fg:
		return t.Ink(g, st).Fg.Color
	case plot.Dim:
		return t.Ink(g, st).Muted.Color
	case plot.Mute:
		return t.Ink(g, st).Faint.Color
	case plot.Edge, plot.Track:
		return t.Lines(g).Border
	case plot.Accent, plot.AccentBright:
		return tone(t, token.Accent, g, st)
	case plot.Success:
		return tone(t, token.Success, g, st)
	case plot.Warning:
		return tone(t, token.Warning, g, st)
	case plot.Error:
		return tone(t, token.Danger, g, st)
	case plot.Info:
		return tone(t, token.Info, g, st)
	case plot.Series1, plot.Series2, plot.Series3, plot.Series4, plot.Series5, plot.Series6:
		c := t.Series(int(r[len(r)-1] - '1'))
		if t.Depth() >= token.Color16 && t.Dark() && c.Kind() == token.KindANSI && c.Index() >= 1 && c.Index() <= 6 {
			return token.ANSI(c.Index() + 8)
		}
		return c
	case plot.Heat1, plot.Heat2, plot.Heat3, plot.Heat4, plot.Heat5:
		n := int(r[len(r)-1] - '0')
		top := t.Family(token.Accent, g, st).Text.Color
		if t.Depth() >= token.Color16 {
			return [...]token.Color{token.ANSI(8), token.ANSI(4), token.ANSI(12), token.ANSI(5), token.ANSI(13)}[n-1]
		}
		return fit(t, token.Mix(t.Shown(ground), t.Shown(top), 0.12+0.22*float64(n-1)))
	}
	return t.Ink(g, st).Fg.Color
}

func tone(t *token.Fitted, fm token.Family, g token.Ground, st token.State) token.Color {
	v := t.Family(fm, g, st)
	if v.Text.Color == token.Default {
		return v.Solid
	}
	return v.Text.Color
}

func fit(t *token.Fitted, c token.RGB) token.Color {
	if t.Depth() == token.Color256 {
		return token.Indexed(token.To256(c))
	}
	return token.Truecolor(c)
}
