package app

import (
	"image"
	"image/color"
	"math"
	"time"

	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type overlayExit struct {
	start    time.Time
	rect     image.Rectangle
	cells    []kcell.Cell
	styles   []kcell.Style
	clusters map[int]string
	snap     bool
	scrim    bool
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
		x.cells = make([]kcell.Cell, 0, n)
		x.styles = make([]kcell.Style, 0, n)
	}
	x.cells, x.styles = x.cells[:0], x.styles[:0]
	clear(x.clusters)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for _, c := range canvas.Row(y)[r.Min.X:r.Max.X] {
			if c.Flags&kcell.FlagCluster != 0 {
				if x.clusters == nil {
					x.clusters = map[int]string{}
				}
				x.clusters[len(x.cells)] = canvas.Tab.ClusterOf(c.Rune)
			}
			x.cells = append(x.cells, c)
			x.styles = append(x.styles, canvas.Tab.StyleOf(c.Style))
		}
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
		groundBg = theme.UIPtr().Canvas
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
	tab := canvas.Tab
	for y := r.Min.Y; y < r.Max.Y; y++ {
		line := canvas.Row(y)
		base := (y - r.Min.Y) * w
		for lx, g := range x.cells[base : base+w] {
			u := &line[r.Min.X+lx]
			if kittyCell(u) {
				continue
			}
			out, st, fromSnap := m.crossCell(g, x.styles[base+lx], *u, tab.StyleOf(u.Style), p, groundFg, groundBg)
			if fromSnap && out.Flags&kcell.FlagCluster != 0 {
				out.Rune = tab.Cluster(x.clusters[base+lx])
			}
			out.Style = tab.Style(st)
			*u = out
		}
		mendEdges(line, r.Min.X, r.Max.X)
		canvas.Touch(y)
	}
}

func (m *OS) crossCell(g kcell.Cell, gs kcell.Style, u kcell.Cell, us kcell.Style, p float64, groundFg, groundBg color.Color) (kcell.Cell, kcell.Style, bool) {
	ub := cellconv.ToColor(us.Bg)
	if ub == nil {
		ub = groundBg
	}
	gb := cellconv.ToColor(gs.Bg)
	if gb == nil {
		gb = ub
	}
	bg := m.crossMix(gb, ub, p)
	out, st, fromSnap := u, us, p < 0.5
	if fromSnap {
		out, st = g, gs
		if fg := orColor(cellconv.ToColor(gs.Fg), groundFg); !isNilColor(fg) {
			st.Fg = cellconv.Color(m.crossMix(fg, bg, 2*p))
		}
	} else if fg := orColor(cellconv.ToColor(us.Fg), groundFg); !isNilColor(fg) {
		st.Fg = cellconv.Color(m.crossMix(bg, fg, 2*p-1))
	}
	if gs.Bg == kcell.Default && us.Bg == kcell.Default {
		st.Bg = us.Bg
	} else {
		st.Bg = cellconv.Color(bg)
	}
	return out, st, fromSnap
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

func mendEdges(line []kcell.Cell, x0, x1 int) {
	for _, x := range [...]int{x0 - 1, x0, x1 - 1, x1} {
		if x < 0 || x >= len(line) {
			continue
		}
		c := &line[x]
		switch {
		case c.Width > 1 && (x+1 >= len(line) || line[x+1].Width != 0):
			c.Rune, c.Flags, c.Width = ' ', 0, 1
		case c.Width == 0 && (x == 0 || line[x-1].Width < 2):
			c.Rune, c.Flags, c.Width = ' ', 0, 1
		}
	}
}
