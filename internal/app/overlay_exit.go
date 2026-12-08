package app

import (
	"image"
	"image/color"
	"math"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"tuios.dev/vt"
)

type overlayExit struct {
	start time.Time
	rect  image.Rectangle
	cells []uv.Cell
	snap  bool
	scrim bool
}

type crossKey struct {
	a, b uint32
	k    uint8
}

func (m *OS) snapOverlay(canvas *frameCanvas, id string, bounds image.Rectangle) {
	i, ok := modalIndex[id]
	if !ok || !m.fadeAllowed() {
		return
	}
	x := &m.motion.exits[i]
	if !x.start.IsZero() {
		return
	}
	r := bounds.Intersect(canvas.Bounds())
	if r.Empty() {
		x.snap = false
		return
	}
	n := r.Dx() * r.Dy()
	if cap(x.cells) < n {
		x.cells = make([]uv.Cell, n)
	}
	x.cells = x.cells[:0]
	for y := r.Min.Y; y < r.Max.Y; y++ {
		x.cells = append(x.cells, canvas.Lines[y][r.Min.X:r.Max.X]...)
	}
	x.rect, x.snap = r, true
}

func (m *OS) beginExit(i int, now time.Time) {
	x := &m.motion.exits[i]
	if !x.snap || !x.start.IsZero() {
		return
	}
	x.start, x.snap = now, false
	x.scrim = modalOverlays[i].scrim && m.Settings.ModalDim > 0
	m.motion.exiting++
}

func (m *OS) endExit(i int) {
	x := &m.motion.exits[i]
	x.snap = false
	if !x.start.IsZero() {
		x.start = time.Time{}
		m.motion.exiting--
	}
	if m.motion.exiting == 0 {
		m.dropExitCells()
	}
}

func (m *OS) endExits() {
	for i := range m.motion.exits {
		if !m.motion.exits[i].start.IsZero() {
			m.endExit(i)
		}
	}
}

func (m *OS) dropExitCells() {
	for i := range m.motion.exits {
		if x := &m.motion.exits[i]; x.start.IsZero() && !x.snap {
			x.cells = nil
		}
	}
	m.motion.cross = nil
}

func (m *OS) retireExits(now time.Time) {
	if m.motion.exiting == 0 {
		return
	}
	if !m.fadeAllowed() {
		m.endExits()
		return
	}
	d := m.fadeLength()
	for i := range m.motion.exits {
		if start := m.motion.exits[i].start; !start.IsZero() && now.Sub(start) >= d {
			m.endExit(i)
		}
	}
}

func (m *OS) scrimStillOpen() bool {
	for i := range modalOverlays {
		if m.motion.open&(1<<i) != 0 && modalOverlays[i].scrim {
			return true
		}
	}
	return false
}

func (m *OS) drawOverlayExits(canvas *frameCanvas, now time.Time) {
	mo := &m.motion
	d := m.fadeLength()
	if d <= 0 {
		return
	}
	var scrim uint8
	for i := range mo.exits {
		if x := &mo.exits[i]; !x.start.IsZero() && x.scrim {
			scrim = max(scrim, fadeLevel(x.start, now, d))
		}
	}
	if scrim > 0 && !m.scrimStillOpen() {
		m.drawImageSymbols(canvas)
		m.applyScrimAt(canvas, canvas.Bounds(), m.Settings.ModalDim, scrim)
	}
	groundFg, groundBg, _ := m.paneDimGround()
	if isNilColor(groundBg) {
		groundBg = theme.UI().Canvas
	}
	for i := range mo.exits {
		x := &mo.exits[i]
		if x.start.IsZero() {
			continue
		}
		level := fadeLevel(x.start, now, d)
		if level == 0 {
			continue
		}
		p := 1 - float64(level)/float64(config.SpotlightLevels-1)
		m.crossFade(canvas, x, p, groundFg, groundBg)
	}
}

func (m *OS) crossFade(canvas *frameCanvas, x *overlayExit, p float64, groundFg, groundBg color.Color) {
	r := x.rect.Intersect(canvas.Bounds())
	if r != x.rect || len(x.cells) != r.Dx()*r.Dy() {
		return
	}
	w := r.Dx()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		line := canvas.Lines[y]
		row := x.cells[(y-r.Min.Y)*w : (y-r.Min.Y+1)*w]
		for lx, g := range row {
			u := &line[r.Min.X+lx]
			if vt.IsKittyPlaceholder(u.Content) {
				continue
			}
			*u = m.crossCell(g, *u, p, groundFg, groundBg)
		}
		mendEdges(line, r.Min.X, r.Max.X)
	}
}

func (m *OS) crossCell(g, u uv.Cell, p float64, groundFg, groundBg color.Color) uv.Cell {
	ub := u.Style.Bg
	if isNilColor(ub) {
		ub = groundBg
	}
	gb := g.Style.Bg
	if isNilColor(gb) {
		gb = ub
	}
	bg := m.crossMix(gb, ub, p)
	var out uv.Cell
	if p < 0.5 {
		out = g
		if fg := orColor(g.Style.Fg, groundFg); !isNilColor(fg) {
			out.Style.Fg = m.crossMix(fg, bg, 2*p)
		}
	} else {
		out = u
		if fg := orColor(u.Style.Fg, groundFg); !isNilColor(fg) {
			out.Style.Fg = m.crossMix(bg, fg, 2*p-1)
		}
	}
	if isNilColor(g.Style.Bg) && isNilColor(u.Style.Bg) {
		out.Style.Bg = u.Style.Bg
	} else {
		out.Style.Bg = bg
	}
	return out
}

func orColor(c, or color.Color) color.Color {
	if isNilColor(c) {
		return or
	}
	return c
}

func (m *OS) crossMix(a, b color.Color, t float64) color.Color {
	k := uint8(math.Round(min(max(t, 0), 1) * 16))
	switch {
	case isNilColor(a) || k >= 16:
		return b
	case isNilColor(b) || k == 0:
		return a
	}
	key := crossKey{packColor8(a), packColor8(b), k}
	if key.a == key.b {
		return b
	}
	if c, ok := m.motion.cross[key]; ok {
		return c
	}
	if m.motion.cross == nil || len(m.motion.cross) > 4096 {
		m.motion.cross = map[crossKey]color.Color{}
	}
	c := chromekit.MixColors(a, b, float64(k)/16)
	m.motion.cross[key] = c
	return c
}

func mendEdges(line uv.Line, x0, x1 int) {
	for _, x := range [...]int{x0 - 1, x0, x1 - 1, x1} {
		if x < 0 || x >= len(line) {
			continue
		}
		c := &line[x]
		switch {
		case c.Width > 1 && (x+1 >= len(line) || line[x+1].Width != 0):
			c.Content, c.Width = " ", 1
		case c.Width == 0 && (x == 0 || line[x-1].Width < 2):
			c.Content, c.Width = " ", 1
		}
	}
}
