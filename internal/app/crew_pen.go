package app

import (
	"image"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const (
	crewUp = 1 << iota
	crewRight
	crewDown
	crewLeft
)

const (
	crewLineLow  = 1
	crewLineCard = 2
	crewLineOn   = 5
)

var (
	crewBox      = [16]string{" ", "╵", "╶", "╰", "╷", "│", "╭", "├", "╴", "╯", "─", "┴", "╮", "┤", "┬", "┼"}
	crewBoxASCII = [16]string{" ", "|", "-", "+", "|", "|", "+", "+", "-", "+", "-", "+", "+", "+", "+", "+"}
	crewBars     = [9]string{" ", "▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}
	crewBarsText = [9]string{" ", "_", ".", ",", "-", "=", "+", "*", "#"}
)

const (
	crewStrokeThin = iota
	crewStrokeWork
	crewStrokeWait
	crewStrokeStop
	crewStrokeUnknown
)

var (
	crewStrokesASCII = [...]string{"-", "=", "!", "x", "."}
	crewStrokesPlain = [...]string{"─", "━", "╍", "┅", "┈"}
)

type crewPoint struct{ x, y int }

type crewCell struct {
	mask, net uint8
	rank      uint8
	lock      bool
	stroke    uint8
	ink       color.Color
}

type crewPlaceBox struct {
	node           int
	x0, y0, x1, y1 int
}

type crewInkKey struct {
	a, b color.Color
	t    int
}

type crewPen struct {
	c     *ckCanvas
	l     ckLook
	top   int
	w, h  int
	cells []crewCell
	inks  map[crewInkKey]color.Color
	inkAt uint64
	mod   *crewModel
	m     *OS
	now   time.Time
	at    int64
	sel   int
	onWay map[int]bool
	full  float64
	group float64
	total float64
	cell  image.Point
	png   crewPNGPool
}

func (p *crewPen) measure() {
	p.full = p.scale()
	p.group, p.total = 0, 0
	for _, g := range p.mod.crews {
		p.group = max(p.group, slices.Max(p.sum(g.all(), crewBuckets, true)))
	}
	if p.mod.lead >= 0 {
		p.total = crewStep(slices.Max(p.sum(p.leads(), crewBuckets, true)))
	}
	p.group = crewStep(p.group)
}

//go:noinline
func (p *crewPen) leads() []int {
	return append([]int{p.mod.lead}, p.mod.under(p.mod.lead)...)
}

func crewStep(most float64) float64 {
	full := 25.0
	for full < most {
		full *= 2
	}
	return full
}

func (p *crewPen) scale() float64 {
	most := 0.0
	for i := range p.mod.nodes {
		if u := p.mod.nodes[i].usage; u != nil {
			for _, s := range u.points {
				if s.CPU != nil {
					most = max(most, *s.CPU)
				}
			}
		}
	}
	return crewStep(min(most, 800))
}

func (p *crewPen) age(at int64) string {
	if at > 0 && p.now.Sub(time.Unix(0, at)) < time.Minute {
		return "now"
	}
	return units.Waited(at, p.now)
}

func (p *crewPen) clock(at int64) string {
	t := time.Unix(0, at)
	if p.now.Sub(t) >= 24*time.Hour {
		return units.Waited(at, p.now)
	}
	return t.In(p.now.Location()).Format("15:04")
}

func (p *crewPen) begin(m *OS, c *ckCanvas, l ckLook, top int, now time.Time) {
	p.m, p.c, p.l, p.top, p.now, p.w, p.h = m, c, l, top, now, c.w, c.h
	if n := c.w * c.h; cap(p.cells) < n {
		p.cells = make([]crewCell, n)
	} else {
		p.cells = p.cells[:n]
		clear(p.cells)
	}
	if p.inks == nil || p.inkAt != m.Inbox.ck.lookGen {
		p.inks, p.inkAt = map[crewInkKey]color.Color{}, m.Inbox.ck.lookGen
	}
	mp := &m.Inbox.ck.mp
	p.mod, p.at = mp.model, 0
	for _, h := range mp.hosts {
		p.at = max(p.at, h.sampled)
	}
	mp.boxes, mp.routes = mp.boxes[:0], map[int][]crewPoint{}
	p.cell = m.crewCurveCell()
	for _, cv := range mp.curves {
		cv.used = false
	}
}

func (p *crewPen) mix(a, b color.Color, t float64) color.Color {
	if p.l.pal.Depth == chromekit.Depth16 || noColor(a) || noColor(b) {
		if t < 0.5 {
			return a
		}
		return b
	}
	k := crewInkKey{a, b, int(t*32 + 0.5)}
	if c, ok := p.inks[k]; ok {
		return c
	}
	c := ckFlat(chromekit.Shown(chromekit.MixColors(a, b, float64(k.t)/32)))
	p.inks[k] = c
	return c
}

func (p *crewPen) put(x, y, limit int, segs ...ckSeg) int {
	end := p.c.text(x, y, limit, segs...)
	if y >= 0 && y < p.h {
		for i := max(x, 0); i < min(end, p.w); i++ {
			p.cells[y*p.w+i].lock = true
		}
	}
	return end
}

//go:noinline
func (p *crewPen) text(x, y, limit int, t string, ink color.Color) int {
	return p.put(x, y, limit, ckSeg{t: t, fg: ink})
}

func (p *crewPen) mutedRight(right, y int, t string) int {
	x := right - ansi.StringWidth(t)
	p.text(x, y, right, t, p.l.pal.FgMute)
	return x
}

func (p *crewPen) putR(right, y int, segs ...ckSeg) int {
	x := right - ckWidth(segs...)
	p.put(x, y, right, segs...)
	return x
}

func (p *crewPen) seg(x, y int, mask, net, rank uint8, ink color.Color) {
	if x < 0 || y < 0 || x >= p.w || y >= p.h {
		return
	}
	c := &p.cells[y*p.w+x]
	switch {
	case c.mask == 0:
		c.mask, c.net, c.rank, c.ink = mask, net, rank, ink
	case c.net != net && net != 0 && c.net != 0:
		if rank > c.rank {
			c.mask, c.net, c.rank, c.ink, c.stroke = mask, net, rank, ink, crewStrokeThin
		}
	default:
		c.mask |= mask
		if rank >= c.rank && c.stroke == crewStrokeThin {
			c.rank, c.ink = rank, ink
		}
	}
}

func (p *crewPen) path(net, rank uint8, ink color.Color, pts ...crewPoint) {
	for i := 0; i+1 < len(pts); i++ {
		a, b := pts[i], pts[i+1]
		if a.y == b.y {
			d, in, out := 1, uint8(crewLeft), uint8(crewRight)
			if b.x < a.x {
				d, in, out = -1, crewRight, crewLeft
			}
			for x := a.x; ; x += d {
				var k uint8
				if x != a.x {
					k |= in
				}
				if x != b.x {
					k |= out
				}
				p.seg(x, a.y, k, net, rank, ink)
				if x == b.x {
					break
				}
			}
			continue
		}
		d, in, out := 1, uint8(crewUp), uint8(crewDown)
		if b.y < a.y {
			d, in, out = -1, crewDown, crewUp
		}
		for y := a.y; ; y += d {
			var k uint8
			if y != a.y {
				k |= in
			}
			if y != b.y {
				k |= out
			}
			p.seg(a.x, y, k, net, rank, ink)
			if y == b.y {
				break
			}
		}
	}
}

func (p *crewPen) frame(x, y, w, h int, rank uint8, ink color.Color) {
	for i := x + 1; i < x+w-1; i++ {
		p.seg(i, y, crewLeft|crewRight, 0, rank, ink)
		p.seg(i, y+h-1, crewLeft|crewRight, 0, rank, ink)
	}
	for j := y + 1; j < y+h-1; j++ {
		p.seg(x, j, crewUp|crewDown, 0, rank, ink)
		p.seg(x+w-1, j, crewUp|crewDown, 0, rank, ink)
	}
	p.seg(x, y, crewDown|crewRight, 0, rank, ink)
	p.seg(x+w-1, y, crewDown|crewLeft, 0, rank, ink)
	p.seg(x, y+h-1, crewUp|crewRight, 0, rank, ink)
	p.seg(x+w-1, y+h-1, crewUp|crewLeft, 0, rank, ink)
}

func (p *crewPen) strokeGlyph(stroke, mask uint8) string {
	switch {
	case stroke == crewStrokeThin && p.l.ascii:
		return crewBoxASCII[mask&15]
	case stroke == crewStrokeThin:
		return crewBox[mask&15]
	case p.l.ascii:
		return crewStrokesASCII[stroke]
	case stroke == crewStrokeUnknown || noColor(p.l.pal.Attention) || theme.ColorProfile() <= colorprofile.ASCII:
		return crewStrokesPlain[stroke]
	}
	return "━"
}

func (p *crewPen) flush() {
	for y := range p.h {
		for x := range p.w {
			c := &p.cells[y*p.w+x]
			if c.mask == 0 || c.lock {
				continue
			}
			p.c.cluster(x, y, p.strokeGlyph(c.stroke, c.mask), ckColor(c.ink))
		}
	}
}

func (p *crewPen) meter(x, y, w int, share float64) {
	if y < 0 || y >= p.h {
		return
	}
	n := min(int(float64(w)*share+0.5), w)
	if share > 0.02 {
		n = max(n, 1)
	}
	busy := p.l.pal.Busy
	low := p.mix(busy, p.l.canvas, 0.45)
	for i := range n {
		c := &p.cells[y*p.w+x+i]
		if c.mask == 0 {
			continue
		}
		c.stroke, c.rank = crewStrokeWork, 50
		c.ink = p.mix(low, busy, min(float64(i+1)/float64(w)*1.4+0.1, 1))
	}
}

func (p *crewPen) sum(ids []int, n int, cpu bool) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = -1
	}
	for _, id := range ids {
		u := p.mod.nodes[id].usage
		if u == nil {
			continue
		}
		for i, v := range u.series(n, p.at, cpu) {
			if v >= 0 {
				out[i] = max(out[i], 0) + v
			}
		}
	}
	return out
}

func (p *crewPen) graph(x, y, w, h int, ids []int, n int, cpu bool, full float64, ink color.Color) {
	vals := p.sum(ids, n, cpu)
	if p.curve(x, y, w, h, ids, n, cpu, vals, full, ink) {
		return
	}
	bars := &crewBars
	if p.l.ascii {
		bars = &crewBarsText
	}
	for i := range w {
		v := vals[i*len(vals)/w]
		if v < 0 {
			continue
		}
		n := min(max(int(v/full*float64(h*8)+0.5), 1), h*8)
		for j := range h {
			k := min(max(n-8*(h-1-j), 0), 8)
			if k == 0 {
				continue
			}
			tone := p.mix(ink, p.l.canvas, 0.72-0.6*float64(h-j)/float64(h))
			if h == 1 {
				tone = p.mix(p.mix(ink, p.l.canvas, 0.55), ink, min(0.2+v/full*1.1, 1))
			}
			if v <= 0.004*full {
				tone = p.l.edge
			}
			p.text(x+i, y+j, 0, bars[k], tone)
		}
	}
}

func (p *crewPen) heading(x, y, w int, title, right string) {
	end := x + w
	if right != "" {
		end = p.putR(end, y, ckSeg{t: right, fg: p.l.pal.Fg, attrs: ckBold}) - 2
	}
	n := p.put(x, y, end, ckSeg{t: ckTrunc(title, end-x), fg: p.l.pal.FgDim, attrs: ckBold}) + 2
	p.c.hline(n, y, end-n, hzGlyph(), p.l.edge)
}

func (p *crewPen) counts(x, y, limit, gap int, ids []int) int {
	n := p.mod.counts(ids)
	for _, i := range ids {
		if a := &p.mod.nodes[i]; a.class == crewQuiet && a.e.State == "done" {
			n[crewQuiet]--
			n[crewReview]++
		}
	}
	l := p.l
	for _, k := range [...]struct {
		n     int
		state string
	}{{n[crewNeeds], "needs_input"}, {n[crewStopped], "errored"}, {n[crewWorks], "working"}, {n[crewUnknown], "unknown"}, {n[crewReview], "done"}, {n[crewQuiet], "idle"}} {
		if k.n == 0 {
			continue
		}
		g, ink := l.ckMark(k.state, false)
		if k.state == "unknown" {
			g = l.ckStateMark(k.state, ckGlyph{"┈", "┈", "."})
		}
		segs := []ckSeg{{t: g + " ", fg: ink}, {t: strconv.Itoa(k.n), fg: l.pal.Fg, attrs: ckBold}}
		if x+ckWidth(segs...) > limit {
			break
		}
		x = p.put(x, y, limit, segs...) + gap
	}
	return x
}

func crewCores(cpu float64) string {
	if cpu < 5 {
		return "0 cores"
	}
	return strconv.FormatFloat(cpu/100, 'f', 1, 64) + " cores"
}

func crewMemory(n int64) string {
	gb := float64(n) / (1 << 30)
	switch {
	case gb >= 10:
		return strconv.Itoa(int(gb+0.5)) + " GB"
	case gb >= 0.1:
		return strconv.FormatFloat(gb, 'f', 1, 64) + " GB"
	}
	return strconv.Itoa(int(n>>20)) + " MB"
}

func (p *crewPen) loadEdge(x, y, w int, ids []int, full float64, crew bool) {
	cpu, mem, measured := p.mod.load(ids)
	if mem == 0 && !measured {
		return
	}
	end := x + w - 2
	if mem > 0 {
		end = p.mutedRight(end, y, " "+crewMemory(mem)+" ") - 1
	}
	if !measured {
		return
	}
	t := " " + strconv.Itoa(int(cpu+0.5)) + "% "
	if crew {
		t = " " + crewCores(cpu) + " "
	}
	ink := ckSeg{t: t, fg: p.l.pal.FgDim}
	if cpu >= 100 {
		ink.fg, ink.attrs = p.l.pal.Fg, ckBold
	}
	if end-ckWidth(ink) < x+2 {
		return
	}
	end = p.putR(end, y, ink)
	p.meter(x+1, y, end-x-1, min(cpu/full, 1))
}

func (p *crewPen) edgeInk(n *crewNode) color.Color {
	pal := &p.l.pal
	switch n.class {
	case crewNeeds:
		return p.mix(p.l.canvas, pal.Attention, 0.8)
	case crewStopped:
		return p.mix(p.l.canvas, pal.Warn, 0.8)
	case crewWorks:
		return p.mix(p.l.edge, pal.FgMute, 0.3)
	}
	return p.l.edge
}

func (p *crewPen) lineInk() color.Color { return p.mix(p.l.edge, p.l.pal.FgMute, 0.3) }

func (p *crewPen) lineStyle(on bool) (color.Color, uint8) {
	if on {
		return p.l.pal.AccentBright, crewLineOn
	}
	return p.lineInk(), crewLineLow
}

func (p *crewPen) routeStyle(ids []int) (color.Color, uint8) {
	for _, i := range ids {
		if p.onWay[i] {
			return p.lineStyle(true)
		}
	}
	return p.lineStyle(false)
}

func (p *crewPen) card(i, x, y, w, h int, place bool) {
	on := i == p.sel
	n := &p.mod.nodes[i]
	ink, rank := p.edgeInk(n), uint8(crewLineCard)
	if on {
		ink, rank = p.l.pal.AccentBright, crewLineOn-1
	}
	if !place {
		rank = crewLineOn
	} else if f, ok := p.m.Inbox.ck.mp.flash[n.key]; ok {
		ink = p.mix(p.flashInk(f), ink, f.gone(p.now))
	}
	p.frame(x, y, w, h, rank, ink)
	end := p.titleLine(n, x+1, y, w-2)
	if on {
		p.markName(x+4, y, end)
	}
	if place {
		p.box(i, x, y, w, h)
	}
}

//go:noinline
func (p *crewPen) box(i, x, y, w, h int) {
	ck := &p.m.Inbox.ck
	ck.mp.boxes = append(ck.mp.boxes, crewPlaceBox{node: i, x0: x, y0: y, x1: x + w, y1: y + h})
	ck.hits = append(ck.hits, ckHit{x0: x, y0: p.top + y, x1: x + w, y1: p.top + y + h, kind: ckHitRow, key: p.mod.nodes[i].row.key})
}

func (p *crewPen) name(n *crewNode, width int, on, bold bool) ckSeg {
	s := p.nameInk(n, on, bold)
	s.t = ckTrunc(p.titleOf(n), width)
	return s
}

func (p *crewPen) nameInk(n *crewNode, on, bold bool) ckSeg {
	s := ckSeg{fg: p.l.pal.Fg}
	if on {
		s.fg = p.l.pal.AccentBright
	} else if n.class == crewQuiet {
		s.fg = p.l.pal.FgDim
	}
	if bold {
		s.attrs = ckBold
	}
	return s
}

//go:noinline
func (p *crewPen) markName(x, y, end int) {
	p.c.mark(p.l.pal, x, y, end-x, 1, ckOn)
}

func (p *crewPen) rowNumber(i, right, y int) int {
	n := &p.mod.nodes[i]
	num := ckSeg{fg: p.l.pal.FgMute}
	switch {
	case !p.quiet(i) && n.measured:
		num.t = strconv.Itoa(int(n.cpu+0.5)) + "%"
		if n.cpu >= 100 {
			num.fg, num.attrs = p.l.pal.Fg, ckBold
		}
	case n.at > 0:
		num.t = p.age(n.at)
	default:
		return right
	}
	return p.putR(right, y, num)
}

func (p *crewPen) titleOf(n *crewNode) string {
	if t := printableTitle(n.e.Title); t != "" {
		return t
	}
	return shortWindowLabel(n.e.WindowID)
}

func (p *crewPen) titleLine(n *crewNode, x, y, w int) int {
	g, ink := p.l.ckMark(n.e.State, n.e.DoneSeen)
	since := ""
	if n.at > 0 {
		since = p.age(n.at)
	}
	right := strings.TrimSpace(ckHarness(n.e.Harness) + " " + since)
	name := p.titleOf(n)
	if ansi.StringWidth(name)+ansi.StringWidth(right)+7 > w {
		right = since
	}
	room := w
	if right != "" {
		room = p.mutedRight(x+w, y, " "+right+" ") - x
	}
	s := p.nameInk(n, false, true)
	s.t = ckTrunc(name, room-5) + " "
	return p.put(x, y, x+room, ckSeg{t: " " + g + " ", fg: ink}, s) - 1
}

func (p *crewPen) saying(n *crewNode) (string, color.Color) {
	pal := &p.l.pal
	if n.e.State == "done" && n.last != "" {
		return n.last, pal.Fg
	}
	switch n.class {
	case crewUnknown:
		return p.stateWords(n), pal.FgMute
	case crewNeeds:
		if n.last != "" {
			return n.last, pal.Attention
		}
	case crewStopped:
		if n.last != "" {
			return n.last, pal.Warn
		}
	}
	if n.work != "" {
		return n.work, pal.FgDim
	}
	if n.last != "" {
		return n.last, pal.FgDim
	}
	return p.stateWords(n), pal.FgMute
}

func helperSummary(e sidebarAgentEntry, names bool) string {
	count := max(e.Subagents, len(e.Children))
	if count == 0 {
		return ""
	}
	label := plural.Count(count, "helper")
	if names && len(e.Children) > 0 {
		var list []string
		for _, c := range e.Children {
			list = append(list, firstNonEmptyStr(printableTitle(c.Type), subagentName(c)))
		}
		label += "  " + strings.Join(list, ", ")
	}
	return label
}

func (p *crewPen) second(n *crewNode) string {
	if label := helperSummary(n.e, false); label != "" {
		return label
	}
	first, _ := p.saying(n)
	for _, t := range []string{n.last, n.work} {
		if t != "" && t != first {
			return t
		}
	}
	return ""
}

func (p *crewPen) stateWords(n *crewNode) string {
	switch n.e.State {
	case "needs_input":
		return "needs you"
	case "errored":
		return "stopped on an error"
	case "limit_reached":
		return "limit reached"
	case "working":
		return "working"
	case "done":
		if !n.e.DoneSeen {
			return "to review"
		}
		return "done"
	case "unknown":
		return "No output"
	}
	return "idle"
}

func (p *crewPen) agentCard(i, x, y, w, h int) {
	n := &p.mod.nodes[i]
	p.card(i, x, y, w, h, true)
	t, ink := p.saying(n)
	lines := []string{ckTrunc(t, w-4)}
	if p.asks(i) {
		lines = crewWrap(t, w-4, max(h-2, 1))
	}
	for k, line := range lines {
		p.text(x+2, y+1+k, x+w-2, line, ink)
	}
	if h > 3 && len(lines) < 2 {
		room := w - 4
		if n.usage != nil && n.measured && w >= 30 {
			p.graph(x+w-14, y+2, 12, 1, []int{i}, 12, true, p.full, p.l.pal.Busy)
			room -= 14
		}
		p.text(x+2, y+2, x+2+room, ckTrunc(p.second(n), room), p.l.pal.FgMute)
	}
	p.loadEdge(x, y+h-1, w, []int{i}, p.full, false)
}

func (p *crewPen) agentLine(i, x, y, w, nameW int, on bool) {
	n := &p.mod.nodes[i]
	g, ink := p.l.ckMark(n.e.State, n.e.DoneSeen)
	right := p.rowNumber(i, x+w-2, y)
	right = min(right, x+w-6) - 2
	if right-x-6-nameW < 10 {
		nameW = right - x - 4
	}
	s := p.name(n, min(nameW, right-x-4), on, on)
	p.put(x+2, y, right, ckSeg{t: g + " ", fg: ink}, s)
	if at := x + 4 + nameW + 2; right-at >= 10 {
		t, tone := p.saying(n)
		if n.class != crewNeeds && n.class != crewStopped {
			tone = p.l.pal.FgMute
		}
		p.text(at, y, right, ckTrunc(t, right-at), tone)
	}
	if on {
		p.markName(x+2, y, x+w-2)
	}
	p.box(i, x+1, y, w-2, 1)
}
