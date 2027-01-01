package app

import (
	"image/color"
	"math"
	"time"

	"github.com/charmbracelet/x/ansi"
	kcell "tuios.dev/cell"
	"tuios.dev/swatch"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type themeTransition struct {
	gen     uint64
	style   string
	pending bool
	asked   time.Time
	start   time.Time
	dur     time.Duration
	soft    bool

	drawn    bool
	lastText string
	old      *frameCanvas
	oldGen   uint32
	mix      map[uint64]kcell.Color
	styles   map[uint64]uint16
	stylesOf uint32
}

const (
	themeMixLevels = 32
	themeEdgeRows  = 1.0
	themeMixMax    = 4096
)

func (t *themeTransition) running() bool { return t.style != "" }

func (t *themeTransition) end() {
	t.style, t.pending = "", false
	t.start, t.asked = time.Time{}, time.Time{}
	t.old, t.mix, t.styles = nil, nil, nil
}

func (m *OS) noticeThemeChange() {
	t := &m.themeFx
	g := theme.Generation()
	if g == t.gen {
		return
	}
	t.gen = g
	if !t.drawn {
		return
	}
	style := m.Settings.ThemeTransitionStyle()
	soft := theme.Depth() == chromekit.DepthTrueColor
	if style == config.ThemeTransitionFade && !soft {
		style = config.ThemeTransitionNone
	}
	if style == config.ThemeTransitionNone || m.screensaver.active || m.themeEditor.open {
		t.end()
		return
	}
	t.style, t.soft, t.pending = style, soft, true
	t.asked = time.Now()
	t.dur = m.Settings.ThemeTransitionDuration()
	m.renderSkipped = false
}

func (m *OS) themeTransitionFrame() time.Duration {
	frame := config.OverlayFadeFrame
	if fps := m.Settings.NormalFPS; fps > 0 {
		frame = max(frame, time.Second/time.Duration(fps))
	}
	return frame
}

func (m *OS) expireThemeTransition(now time.Time) bool {
	t := &m.themeFx
	if !t.running() {
		return false
	}
	from := t.start
	if from.IsZero() {
		from = t.asked
	}
	if now.Sub(from) >= t.dur {
		t.end()
	}
	return true
}

func (m *OS) keepThemeFrame() {
	t := &m.themeFx
	t.pending = false
	w, h := m.GetRenderWidth(), m.GetRenderHeight()
	if w <= 0 || h <= 0 {
		t.end()
		return
	}
	tab := m.frameTable()
	if t.old == nil || t.old.Tab != tab {
		t.old = newFrameCanvas(tab, &m.frameFx, w, h)
	}
	old := t.old
	old.Resize(w, h)
	src := m.renderCanvas
	if src != nil && m.canvasIsFrame && src.W == w && src.H == h && src.Tab == tab {
		copy(old.Cells, src.Cells)
	} else if sh := m.shownFrame(); t.lastText == "" && sh != nil && sh.W == w && sh.H == h && sh.Tab == tab {
		copy(old.Cells, sh.Cells)
	} else {
		old.Clear()
		old.Parse(0, 0, t.lastText, 0)
	}
	t.oldGen = tab.Gen()
	t.start = time.Now()
}

func themeEase(p float64) float64 {
	p = min(max(p, 0), 1)
	q := 1 - p
	return 1 - q*q*q
}

func (m *OS) applyThemeTransition(canvas *frameCanvas, now time.Time) {
	t := &m.themeFx
	if t.pending || t.old == nil {
		return
	}
	p := float64(now.Sub(t.start)) / float64(t.dur)
	w, h := canvas.Width(), canvas.Height()
	if p >= 1 || t.old.W != w || t.old.H != h || t.old.Tab != canvas.Tab || t.oldGen != canvas.Tab.Gen() {
		t.end()
		return
	}
	e := themeEase(p)
	if t.style == config.ThemeTransitionFade {
		level := uint8(math.Round(e * themeMixLevels))
		for y := range h {
			line, old := canvas.Row(y), t.old.Row(y)
			for x := range min(len(line), len(old)) {
				m.themeBlendCell(canvas.Tab, &line[x], &old[x], level)
			}
		}
		return
	}
	m.themeCircle(canvas, e)
}

func (m *OS) themeCircle(canvas *frameCanvas, e float64) {
	t := &m.themeFx
	w, h := canvas.Width(), canvas.Height()
	cw, ch := m.hostCellSize()
	if cw <= 0 || ch <= 0 {
		cw, ch = 1, 2
	}
	ax, ay := float64(cw), float64(ch)
	cx, cy := float64(w)/2, float64(h)/2
	edge := 0.0
	if t.soft {
		edge = themeEdgeRows * ay
	}
	r := e * (math.Hypot(cx*ax, cy*ay) + edge)
	inner := max(r-edge, 0)
	for y := range h {
		line, old := canvas.Row(y), t.old.Row(y)
		dy := (float64(y) + 0.5 - cy) * ay
		lo, hi := circleSpan(r, dy, ax, cx, w)
		if lo >= hi {
			copy(line, old)
			continue
		}
		copy(line[:lo], old[:lo])
		copy(line[hi:], old[hi:])
		if edge == 0 {
			fixWideEdges(line, lo, hi)
			continue
		}
		ilo, ihi := circleSpan(inner, dy, ax, cx, w)
		for x := lo; x < hi && x < len(old); x++ {
			if x >= ilo && x < ihi {
				x = ihi - 1
				continue
			}
			f := (r - math.Hypot((float64(x)+0.5-cx)*ax, dy)) / edge
			m.themeBlendCell(canvas.Tab, &line[x], &old[x], uint8(math.Round(min(max(f, 0), 1)*themeMixLevels)))
		}
		fixWideEdges(line, lo, hi)
	}
}

func circleSpan(r, dy, ax, cx float64, w int) (lo, hi int) {
	if r <= math.Abs(dy) {
		return 0, 0
	}
	half := math.Sqrt(r*r-dy*dy) / ax
	lo = int(math.Ceil(cx - half - 0.5))
	hi = int(math.Floor(cx+half-0.5)) + 1
	return min(max(lo, 0), w), min(max(hi, 0), w)
}

func (m *OS) themeBlendCell(tab *kcell.Table, n, o *kcell.Cell, l uint8) {
	switch {
	case l >= themeMixLevels:
		return
	case l == 0:
		*n = *o
		return
	}
	st := m.themeBlendStyle(tab, o.Style, n.Style, l)
	if l < themeMixLevels/2 {
		*n = *o
	}
	n.Style = st
}

func (m *OS) themeBlendStyle(tab *kcell.Table, os, ns uint16, l uint8) uint16 {
	if os == ns {
		return os
	}
	t := &m.themeFx
	if t.styles == nil || t.stylesOf != tab.Gen() || len(t.styles) >= themeMixMax*4 {
		t.styles, t.stylesOf = make(map[uint64]uint16, 256), tab.Gen()
	}
	k := uint64(os)<<32 | uint64(ns)<<8 | uint64(l)
	if id, ok := t.styles[k]; ok {
		return id
	}
	o, n := tab.StyleOf(os), tab.StyleOf(ns)
	ink := uint8(min(max(int(l)*5-themeMixLevels*2, 0), themeMixLevels))
	fg := m.themeMixCell(o.Fg, n.Fg, ink)
	bg := m.themeMixCell(o.Bg, n.Bg, l)
	base := n
	if l < themeMixLevels/2 {
		base = o
	}
	base.Fg, base.Bg = fg, bg
	id := tab.Style(base)
	t.styles[k] = id
	return id
}

func packCellColor8(c kcell.Color) uint32 {
	v := uint32(c)
	switch v >> 24 {
	case 3:
		return v & 0xffffff
	case 1:
		r, g, b, _ := ansi.BasicColor(v & 15).RGBA()
		return (r>>8)<<16 | (g>>8)<<8 | (b >> 8)
	case 2:
		r, g, b, _ := ansi.IndexedColor(v & 0xff).RGBA()
		return (r>>8)<<16 | (g>>8)<<8 | (b >> 8)
	default:
		return 0
	}
}

func (m *OS) themeMixCell(a, b kcell.Color, level uint8) kcell.Color {
	if level == 0 {
		return a
	}
	if level >= themeMixLevels {
		return b
	}
	if a == kcell.Default || b == kcell.Default {
		if level < themeMixLevels/2 {
			return a
		}
		return b
	}
	if a == b {
		return b
	}
	pa, pb := packCellColor8(a), packCellColor8(b)
	if pa == pb {
		return b
	}
	k := uint64(pa)<<32 | uint64(pb)<<8 | uint64(level)
	t := &m.themeFx
	c, ok := t.mix[k]
	if !ok {
		if t.mix == nil {
			t.mix = make(map[uint64]kcell.Color, 256)
		} else if len(t.mix) >= themeMixMax {
			clear(t.mix)
		}
		ca := color.RGBA{R: uint8(pa >> 16), G: uint8(pa >> 8), B: uint8(pa), A: 0xff}
		cb := color.RGBA{R: uint8(pb >> 16), G: uint8(pb >> 8), B: uint8(pb), A: 0xff}
		mixed := swatch.Mix(ca, cb, float64(level)/themeMixLevels)
		c = kcell.RGB(mixed.R, mixed.G, mixed.B)
		t.mix[k] = c
	}
	if pc := uint32(c) & 0xffffff; pc == pb {
		return b
	} else if pc == pa {
		return a
	}
	return c
}

func fixWideEdges(line []kcell.Cell, lo, hi int) {
	for x := max(lo-1, 0); x <= hi && x < len(line); x++ {
		c := &line[x]
		switch {
		case c.Width > 1 && (x+1 >= len(line) || line[x+1].Width != 0):
			*c = kcell.BlankStyle(c.Style)
		case c.Width == 0 && (x == 0 || line[x-1].Width < 2):
			*c = kcell.BlankStyle(c.Style)
		}
	}
}
