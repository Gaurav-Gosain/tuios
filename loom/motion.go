package loom

import (
	"image"
	"math"
	"slices"
	"time"

	"tuios.dev/cell"
	"tuios.dev/tml"
)

type effect uint8

const (
	fxNone effect = iota
	fxFade
	fxSlideUp
	fxSlideDown
	fxSlideLeft
	fxSlideRight
	fxIris
	fxDecode
)

func effectOf(name string) effect {
	switch name {
	case "fade":
		return fxFade
	case "slide-up":
		return fxSlideUp
	case "slide-down":
		return fxSlideDown
	case "slide-left":
		return fxSlideLeft
	case "slide-right":
		return fxSlideRight
	case "iris":
		return fxIris
	case "decode":
		return fxDecode
	}
	return fxNone
}

var enterTime = [...]time.Duration{
	fxFade: 200 * time.Millisecond, fxSlideUp: 240 * time.Millisecond, fxSlideDown: 240 * time.Millisecond,
	fxSlideLeft: 240 * time.Millisecond, fxSlideRight: 240 * time.Millisecond,
	fxIris: 320 * time.Millisecond, fxDecode: 560 * time.Millisecond,
}

func exitTime(e effect) time.Duration { return enterTime[e] * 3 / 4 }

// The frame gaps: 30 frames a second while an effect plays, 20 while a
// skeleton shimmers, and the time the shimmer's band takes to cross.
const (
	FrameGap      = time.Second / 30
	shimmerGap    = time.Second / 20
	shimmerPeriod = 1600 * time.Millisecond
	maxStagger    = 12
	maxGhosts     = 16
)

type motion struct {
	b           *box
	enter, exit effect
	start       time.Time
	playing     bool
	skeleton    bool
	ttl         time.Duration
	until       time.Time
	expired     bool
	label       string
	fresh       bool
	parentPtr   string
	parentKey   string
}

type ghost struct {
	r     Rect
	cells []cell.Cell
	eff   effect
	start time.Time
	dur   time.Duration
}

// SetMotion turns the effects on or off, as appearance.motion and calm mode
// do in tuios. Off stops what plays and draws every box as it is.
func (s *Surface) SetMotion(on bool) {
	if on == s.opts.Motion {
		return
	}
	s.opts.Motion = on
	if !on {
		s.ghosts = nil
		for _, m := range s.motions {
			m.playing = false
		}
	}
	s.repaint = true
}

// NextFrame reports how long until the surface wants Render again on its
// own: the next frame of an effect or a skeleton's shimmer, or the end of a
// toast's ttl. False means nothing waits, and the host arms no timer.
func (s *Surface) NextFrame() (time.Duration, bool) {
	var wait time.Duration
	ok := false
	at := func(d time.Duration) {
		if !ok || d < wait {
			wait, ok = max(d, 0), true
		}
	}
	if len(s.ghosts) > 0 {
		at(FrameGap)
	}
	if len(s.motions) == 0 {
		return wait, ok
	}
	now := s.timeNow()
	for _, m := range s.motions {
		if m.b == nil {
			continue
		}
		if m.playing {
			at(FrameGap)
		}
		if m.skeleton && s.opts.Motion {
			at(shimmerGap)
		}
		if m.ttl > 0 && !m.expired {
			at(m.until.Sub(now))
		}
	}
	return wait, ok
}

func (s *Surface) timeNow() time.Time {
	if s.opts.Now != nil {
		return s.opts.Now()
	}
	return time.Now()
}

func (s *Surface) track(b *box, n *tml.Node, vars map[string]any) {
	enter, exit := effectOf(n.AttrString("enter")), effectOf(n.AttrString("exit"))
	_, skel := n.Attr("skeleton")
	var ttl time.Duration
	if n.Type == "toast" {
		if _, set := n.Attr("enter"); !set {
			enter = fxFade
		}
		if _, set := n.Attr("exit"); !set {
			exit = fxFade
		}
		ttl, _ = time.ParseDuration(n.AttrString("ttl"))
	}
	if enter == fxNone && exit == fxNone && !skel && ttl <= 0 {
		return
	}
	if s.motions == nil {
		s.motions = map[string]*motion{}
	}
	now := s.now
	if now.IsZero() {
		now = s.timeNow()
	}
	m := s.motions[b.key]
	if m == nil {
		m = &motion{start: now, playing: enter != fxNone && s.opts.Motion, fresh: true, ttl: ttl}
		if ttl > 0 {
			m.until = now.Add(ttl)
		}
		s.motions[b.key] = m
	}
	was, old := m.skeleton, m.b
	m.b, m.enter, m.exit = b, enter, exit
	if b.parent != nil {
		m.parentPtr, m.parentKey = b.parent.ptr, b.parent.key
	}
	m.skeleton = skel && s.truthy(n, "skeleton", vars)
	if was && !m.skeleton && old != nil && s.opts.Motion && !s.resized && s.buf != nil {
		s.addGhost(old, fxFade)
	}
	if bw, ok := b.w.(*badgeWidget); ok {
		m.label = bw.label
	}
	b.mo = m
}

func (s *Surface) expiredToast(n *tml.Node, key string, vars map[string]any) bool {
	m := s.motions[key]
	if m == nil || !m.expired {
		return false
	}
	if n.Type == "toast" && s.plainText(n, vars) == m.label {
		return true
	}
	delete(s.motions, key)
	return false
}

func (s *Surface) staggerChildren(n *tml.Node, kids []*box) {
	st := n.AttrString("stagger")
	if st == "" || len(kids) < 2 {
		return
	}
	d, err := time.ParseDuration(st)
	if err != nil || d <= 0 {
		return
	}
	d = min(d, time.Second)
	for i, k := range kids {
		if k.mo != nil && k.mo.fresh {
			k.mo.start = k.mo.start.Add(time.Duration(min(i, maxStagger)) * d)
		}
	}
}

func (s *Surface) beginMotion() {
	s.now = s.timeNow()
	s.animate = false
	if len(s.ghosts) > 0 {
		s.repaint = true
		s.ghosts = slices.DeleteFunc(s.ghosts, func(g ghost) bool { return s.now.Sub(g.start) >= g.dur })
	}
	for _, m := range s.motions {
		if m.ttl > 0 && !m.expired && !s.now.Before(m.until) {
			m.expired = true
			s.full = true
		}
		if m.b == nil {
			continue
		}
		if m.playing {
			m.b.dirty, s.animate = true, true
			if s.enterProgress(m) >= 1 {
				m.playing = false
			}
		}
		if m.skeleton && s.opts.Motion {
			m.b.dirty, s.animate = true, true
		}
	}
}

func (s *Surface) departures() {
	for k, m := range s.motions {
		if m.b == nil || s.inTree(m.b) {
			continue
		}
		gone := m.b
		m.b = nil
		if s.opts.Motion && m.exit != fxNone && !s.resized && s.parentAlive(m) {
			s.addGhost(gone, m.exit)
		}
		if !m.expired {
			delete(s.motions, k)
		}
	}
	if len(s.motions) > 1024 {
		for k, m := range s.motions {
			if m.b == nil {
				delete(s.motions, k)
			}
		}
	}
}

func (s *Surface) endMotion() {
	for _, m := range s.motions {
		m.fresh = false
	}
}

func (s *Surface) inTree(b *box) bool {
	for ; b.parent != nil; b = b.parent {
		if !slices.Contains(b.parent.kids, b) {
			return false
		}
	}
	return b == s.root
}

func (s *Surface) parentAlive(m *motion) bool {
	if m.parentPtr == "" {
		return true
	}
	for _, p := range s.byPtr[m.parentPtr] {
		if p.key == m.parentKey && s.inTree(p) {
			return true
		}
	}
	return false
}

func (s *Surface) addGhost(b *box, e effect) {
	r := b.rect.Intersect(rect(0, 0, s.buf.W, s.buf.H))
	if r.Empty() || len(s.ghosts) >= maxGhosts {
		return
	}
	cells := make([]cell.Cell, 0, r.Dx()*r.Dy())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		cells = append(cells, s.buf.Row(y)[r.Min.X:r.Max.X]...)
	}
	switch e {
	case fxSlideUp:
		e = fxSlideDown
	case fxSlideDown:
		e = fxSlideUp
	case fxSlideLeft:
		e = fxSlideRight
	case fxSlideRight:
		e = fxSlideLeft
	}
	s.ghosts = append(s.ghosts, ghost{r: r, cells: cells, eff: e, start: s.now, dur: exitTime(e)})
	s.repaint = true
}

func (s *Surface) enterProgress(m *motion) float64 {
	d := enterTime[m.enter]
	if d <= 0 {
		return 1
	}
	u := float64(s.now.Sub(m.start)) / float64(d)
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	return 1 - (1-u)*(1-u)*(1-u)
}

func (s *Surface) playEnter(b *box, c *canvas) {
	p := s.enterProgress(b.mo)
	if p >= 1 {
		return
	}
	vis := b.rect.Intersect(c.clip).Intersect(rect(0, 0, s.buf.W, s.buf.H))
	if vis.Empty() {
		return
	}
	n := vis.Dx() * vis.Dy()
	if cap(s.fxCells) < n {
		s.fxCells = make([]cell.Cell, n)
	}
	own := s.fxCells[:0]
	for y := vis.Min.Y; y < vis.Max.Y; y++ {
		own = append(own, s.buf.Row(y)[vis.Min.X:vis.Max.X]...)
	}
	ground := "panel"
	if b.parent != nil && b.parent.ground != "" {
		ground = b.parent.ground
	}
	under := cell.BlankStyle(s.pens.id(cell.Default, s.pal.cell(ground), 0, ""))
	s.fxDraw(b.mo.enter, p, vis, own, &under)
}

func (s *Surface) drawGhosts() {
	bounds := rect(0, 0, s.buf.W, s.buf.H)
	for _, g := range s.ghosts {
		if !g.r.In(bounds) {
			continue
		}
		u := float64(s.now.Sub(g.start)) / float64(g.dur)
		u = min(max(u, 0), 1)
		s.fxDraw(g.eff, 1-u*u, g.r, g.cells, nil)
		s.addDamage(g.r)
	}
}

func (s *Surface) fxDraw(e effect, p float64, r Rect, own []cell.Cell, under *cell.Cell) {
	w, h := r.Dx(), r.Dy()
	at := func(lx, ly int) *cell.Cell {
		if lx < 0 || ly < 0 || lx >= w || ly >= h {
			return nil
		}
		return &own[ly*w+lx]
	}
	var sx, sy, off int
	switch e {
	case fxSlideUp, fxSlideDown:
		sy = 1
		if e == fxSlideDown {
			sy = -1
		}
		off = int(math.Round((1 - p) * float64(clampInt(h, 1, 4))))
	case fxSlideLeft, fxSlideRight:
		sx = 1
		if e == fxSlideRight {
			sx = -1
		}
		off = int(math.Round((1 - p) * float64(clampInt(w/4, 2, 8))))
	}
	cx, cy := float64(w)/2, float64(h)/2
	r2 := (cx*cx + 4*cy*cy) * p * p
	s.fxBase, s.fxFg = s.fadeGround(), s.pal.cell("fg")
	step := uint32(p * 48)
	accent := s.pal.cell("accent-bright")
	tab := s.buf.Tab
	for ly := range h {
		s.buf.Touch(r.Min.Y + ly)
		line := s.buf.Row(r.Min.Y + ly)
		shownPrev := true
		for lx := range w {
			x := r.Min.X + lx
			u := line[x]
			if under != nil {
				u = *under
			}
			var out cell.Cell
			o := at(lx, ly)
			shown := true
			switch e {
			case fxFade:
				out = s.fadeCell(*o, u, p)
			case fxSlideUp, fxSlideDown, fxSlideLeft, fxSlideRight:
				src := at(lx-sx*off, ly-sy*off)
				if src == nil {
					out, shown = u, false
				} else {
					out = s.fadeCell(*src, u, p)
				}
			case fxIris:
				dx, dy := float64(lx)+0.5-cx, 2*(float64(ly)+0.5-cy)
				if dx*dx+dy*dy < r2 {
					out = *o
				} else {
					out, shown = u, false
				}
			case fxDecode:
				delay := hash01(lx, -1, 7) * 0.5
				front := (p - delay) / (1 - delay) * float64(h+1)
				switch {
				case float64(ly)+1 <= front:
					out = *o
				case float64(ly) < front && o.Width == 1 && (o.Rune != ' ' || o.Flags != 0):
					out = *o
					i := int(hash01(lx, ly, step) * float64(len(decodeGlyphs)))
					out.Rune, out.Flags = uint32(decodeGlyphs[i]), 0
					st := tab.StyleOf(o.Style)
					st.Fg, st.Attrs = accent, cell.Bold
					out.Style = tab.Style(st)
				default:
					out, shown = u, false
				}
			default:
				out = *o
			}
			if out.Width == 0 && !shownPrev {
				out = u
			}
			shownPrev = shown || out.Width != 0
			line[x] = out
		}
		mendRow(line, r.Min.X, r.Max.X)
	}
}

const decodeGlyphs = `0123456789ABCDEF:=+*<>|/\`

func mendRow(line []cell.Cell, x0, x1 int) {
	for x := max(x0-1, 0); x < min(x1+1, len(line)); x++ {
		c := &line[x]
		switch {
		case c.Width > 1 && (x+1 >= len(line) || line[x+1].Width != 0):
			*c = cell.BlankStyle(c.Style)
		case c.Width == 0 && (x == 0 || line[x-1].Width < 2):
			*c = cell.BlankStyle(c.Style)
		}
	}
}

func (s *Surface) fadeCell(o, u cell.Cell, p float64) cell.Cell {
	if p >= 1 {
		return o
	}
	tab := s.buf.Tab
	base := s.fxBase
	if base == cell.Default {
		switch {
		case p < 1.0/3:
			return u
		case p < 2.0/3:
			st := tab.StyleOf(o.Style)
			st.Attrs |= cell.Faint
			o.Style = tab.Style(st)
		}
		return o
	}
	ust, ost := tab.StyleOf(u.Style), tab.StyleOf(o.Style)
	ub := cmpColor(ust.Bg, base)
	ob := cmpColor(ost.Bg, ub)
	bg := s.mix(ub, ob, p)
	out, st := o, ost
	blankUnder := u.Width == 0 || (u.Rune == ' ' && u.Flags == 0)
	switch {
	case blankUnder:
		st.Fg = s.mix(bg, cmpColor(ost.Fg, s.fxFg), p)
	case p < 0.5 && u.Width == 1 && o.Width == 1:
		out, st = u, ust
		st.Fg = s.mix(cmpColor(ust.Fg, s.fxFg), bg, 2*p)
	default:
		st.Fg = s.mix(bg, cmpColor(ost.Fg, s.fxFg), 2*p-1)
	}
	if ust.Bg == cell.Default && ost.Bg == cell.Default {
		st.Bg = cell.Default
	} else {
		st.Bg = bg
	}
	out.Style = tab.Style(st)
	return out
}

func (s *Surface) fadeGround() cell.Color {
	if s.pal.Depth > Color256 {
		return cell.Default
	}
	if c := s.pal.cell(s.ground()); c != cell.Default {
		return c
	}
	if c := s.pal.cell("canvas"); c != cell.Default {
		return c
	}
	return s.pal.cell("panel")
}

func cmpColor(c, or cell.Color) cell.Color {
	if c == cell.Default {
		return or
	}
	return c
}

type mixKey struct {
	a, b cell.Color
	k    uint8
}

type lastMix struct {
	a, b, c cell.Color
	k       uint8
	ok      bool
}

func (s *Surface) mix(a, b cell.Color, t float64) cell.Color {
	k := uint8(math.Round(min(max(t, 0), 1) * 16))
	switch {
	case a == cell.Default || k >= 16 || a == b:
		return b
	case b == cell.Default || k == 0:
		return a
	}
	if l := &s.lastMix; l.ok && l.k == k && l.a == a && l.b == b {
		return l.c
	}
	key := mixKey{a, b, k}
	if c, ok := s.mixes[key]; ok {
		s.lastMix = lastMix{a: a, b: b, k: k, c: c, ok: true}
		return c
	}
	if s.mixes == nil || len(s.mixes) > 4096 {
		s.mixes = map[mixKey]cell.Color{}
	}
	m := mixRGB(rgbaOf(a), rgbaOf(b), float64(k)/16)
	c := cell.RGB(m.R, m.G, m.B)
	if s.pal.Depth == Color256 {
		c = cell.Index(nearest256(m))
	}
	s.mixes[key] = c
	return c
}

func hash01(x, y int, seed uint32) float64 {
	h := uint64(x)*0x9e3779b97f4a7c15 ^ uint64(y)*0xc2b2ae3d27d4eb4f ^ uint64(seed)*0x165667b19e3779f9 //nolint:gosec // a hash wraps
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	h *= 0xc4ceb9fe1a85ec53
	h ^= h >> 33
	return float64(h>>11) / (1 << 53)
}

func (s *Surface) paintSkeleton(b *box, c *canvas) {
	in := b.inner()
	if cw, ok := b.w.(*cardWidget); ok {
		cw.paint(s, b, c, in)
		in = viewport(b)
	}
	w, h := in.Dx(), in.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	bar := "▅"
	if s.pal.Depth == ASCII {
		bar = "-"
	}
	band, center := 6.0, -1e9
	if s.opts.Motion {
		ph := float64(s.now.Sub(b.mo.start)%shimmerPeriod) / float64(shimmerPeriod)
		center = -band + ph*(float64(w+2*h)+2*band)
	}
	track, lit := s.pal.cell(RoleTrack), s.pal.cell("dim")
	last := h - 1
	if h >= 3 && last%3 == 2 {
		last--
	}
	for y := range h {
		if h >= 3 && y%3 == 2 {
			continue
		}
		frac := 0.6 + 0.35*hash01(y, w, 3)
		if y == last && h > 1 {
			frac = 0.4
		}
		n := max(1, int(float64(w)*frac))
		for x := range n {
			g, fg := bar, track
			if d := math.Abs(float64(x+2*y) - center); d < band/2 {
				st := 1 - d/(band/2)
				switch {
				case s.pal.Depth <= Color256:
					fg = s.mix(track, lit, 0.7*st)
				case st > 0.4 && s.pal.Depth == Color16:
					fg = lit
				case st > 0.4:
					g = "="
				}
			}
			px, py := in.Min.X+x, in.Min.Y+y
			if (image.Point{px, py}).In(c.clip) && px < c.buf.W && py < c.buf.H {
				c.buf.Set(px, py, c.pens.cell(g, 1, c.pens.id(fg, c.bgAt(px, py), 0, "")))
			}
		}
	}
}
