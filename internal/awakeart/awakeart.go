// Package awakeart draws the keep-awake animation. A shaded mug fills with
// coffee, and its steam gathers into the words "Keep awake is on". The mug is
// ray marched once into a buffer, so a frame costs a few particle steps.
package awakeart

import (
	"image/color"
	"math"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// W and H are the size of the card the animation fills, in cells.
const (
	W = 56
	H = 22
)

// Motion is how long the animation moves. Every frame after it is the same
// still frame.
const Motion = 1950 * time.Millisecond

// Caption is the line the steam writes.
const Caption = "Keep awake is on"

const (
	artX, artY = 2, 1
	artW, artH = W - 4, 19
	pxW, pxH   = artW, artH * 2
	capRow     = 1
	subRow     = H - 2
	pxRim      = 14
	pxFoot     = 37
	ss         = 4
	motion     = 1.95
	slowFor    = 0.6
	stepDt     = 1.0 / 120
	fillEnd    = 0.55
	fillTop    = 0.92
	mugH       = 1.25
	pitch      = 0.55
	yaw        = -0.35
	perLetter  = 7
)

// Style holds the colours and the glyph set of one run.
type Style struct {
	Card, Text, Dim, Glaze color.Color
	ANSI                   [16]color.Color
	Colors16               bool
	Colors256              bool
	ASCII                  bool
	Sub                    string
}

// Cell is one cell of the card. A nil Bg is the card colour.
type Cell struct {
	Glyph  string
	Fg, Bg color.Color
	Bold   bool
}

// Player plays one run of the animation. Frames must come in time order.
type Player struct {
	st    Style
	card  rgb
	text  rgb
	dim   rgb
	steam rgb
	tint  rgb
	glaze rgb

	body atomic.Pointer[body]
	done chan struct{}

	scale, top float64
	targets    []target
	ps         []particle
	acc        float64
	steps      int
	born       int
	rnd        rng

	px      *pxbuf
	pxFill  float64
	still   []Cell
	scratch []Cell
	q256    map[uint32]color.Color
}

// New starts a run. The mug renders on other goroutines; Wait blocks until
// it is ready, and frames before that leave the mug out.
func New(st Style) *Player {
	if st.Colors256 {
		paletteOnce.Do(initPalette256)
	}
	p := &Player{st: st, done: make(chan struct{}), rnd: rng{0xc0ffee}}
	p.card = toRGB(st.Card)
	p.text = toRGB(st.Text)
	p.dim = toRGB(st.Dim)
	p.glaze = toRGB(st.Glaze).mul(0.82)
	p.tint = mix(p.glaze, rgb{0.72, 0.69, 0.66}, 0.5).lin()
	p.steam = mix(p.text, rgb{0.85, 0.83, 0.9}, 0.5)
	rim := mugH*math.Cos(pitch) + math.Sin(pitch) + 0.04
	foot := -0.1*math.Cos(pitch) - 1.48*math.Sin(pitch)
	p.scale = (rim - foot) / (pxFoot - pxRim)
	p.top = rim
	p.targets = targets()
	go func() {
		p.body.Store(p.renderBody())
		close(p.done)
	}()
	return p
}

// Wait blocks until the mug is rendered.
func (p *Player) Wait() { <-p.done }

// Frame draws the card at time t since the start, W*H cells row by row. The
// slice is reused by the next call.
func (p *Player) Frame(t time.Duration) []Cell {
	if p.still != nil {
		return p.still
	}
	ts := min(t.Seconds(), motion)
	b := p.body.Load()
	final := ts >= motion && b != nil
	cells := p.scratch
	if final || cells == nil {
		cells = make([]Cell, W*H)
	}
	for i := range cells {
		cells[i] = Cell{Glyph: " "}
	}
	p.advance(ts)
	mugA := smooth(0, 0.25, ts)
	if b != nil {
		fill := fillTop * easeOut(ts/fillEnd)
		if p.px == nil || p.pxFill != fill {
			p.px = b.composite(p, fill, p.px)
			p.pxFill = fill
		}
	}
	p.drawMug(cells, mugA)
	level := p.drawSteam(cells, ts, mugA)
	p.drawWords(cells, level)
	p.drawSub(cells, ts)
	if final {
		p.still = cells
		p.ps, p.targets = nil, nil
		p.body.Store(nil)
		return cells
	}
	p.scratch = cells
	return cells
}

func (p *Player) set(cells []Cell, x, y int, c Cell) {
	if x < 0 || y < 0 || x >= W || y >= H {
		return
	}
	cells[y*W+x] = c
}

func (p *Player) view(x, y float64) (float64, float64) {
	return (x - pxW/2) * p.scale, p.top - (y-pxRim)*p.scale
}

const ramp = " .:-=+*#%@"

func (p *Player) drawMug(cells []Cell, alpha float64) {
	px := p.px
	if px == nil || alpha <= 0 {
		return
	}
	for cy := range artH {
		for cx := range artW {
			i, j := 2*cy*pxW+cx, (2*cy+1)*pxW+cx
			ai, aj := px.a[i]*alpha, px.a[j]*alpha
			if ai < 0.004 && aj < 0.004 {
				continue
			}
			x, y := artX+cx, artY+cy
			if p.st.ASCII || p.st.Colors16 {
				if (px.a[i]+px.a[j])/2 < 0.3 || alpha < 0.3 {
					continue
				}
				l := (px.lum[i]*px.a[i] + px.lum[j]*px.a[j]) / (px.a[i] + px.a[j])
				m := px.mat[i]
				if px.a[j] > px.a[i] {
					m = px.mat[j]
				}
				k := max(int(clamp(l, 0, 0.999)*float64(len(ramp))), 1)
				var fg color.Color
				if p.st.Colors16 {
					fg = p.ansiFor(m, l)
				} else {
					c := px.c[i].mul(px.a[i]).add(px.c[j].mul(px.a[j])).mul(1 / (px.a[i] + px.a[j]))
					fg = p.out(mix(p.card, c, alpha))
				}
				p.set(cells, x, y, Cell{Glyph: ramp[k : k+1], Fg: fg})
				continue
			}
			top, bot := mix(p.card, px.c[i], ai), mix(p.card, px.c[j], aj)
			if top.near(bot) {
				p.set(cells, x, y, Cell{Glyph: " ", Bg: p.out(top)})
				continue
			}
			p.set(cells, x, y, Cell{Glyph: "▀", Fg: p.out(top), Bg: p.out(bot)})
		}
	}
}

func (p *Player) ansiFor(mat int, l float64) color.Color {
	a := p.st.ANSI
	switch mat {
	case matGlaze:
		if l > 0.55 {
			return a[12]
		}
		return a[4]
	case matCoffee:
		return a[3]
	case matCrema:
		return a[11]
	}
	if l > 0.6 {
		return a[15]
	}
	return a[7]
}

func capCol() int { return (artW - len(Caption)) / 2 }

type target struct {
	x, y float64
	cell int
}

func targets() []target {
	cx := capCol()
	var ts []target
	r := rng{0x51f15e}
	for i, ch := range Caption {
		if ch == ' ' {
			continue
		}
		for range perLetter {
			ts = append(ts, target{x: float64((cx+i)*2) + 0.4 + r.f()*1.2, y: float64(capRow*4) + 0.5 + r.f()*3, cell: i})
		}
	}
	mid := float64(artW)
	sort.SliceStable(ts, func(a, b int) bool { return math.Abs(ts[a].x-mid) < math.Abs(ts[b].x-mid) })
	return ts
}

type particle struct {
	x, y, born, seed float64
	tgt              int
}

func (p *Player) surface(tt float64) (float64, float64) {
	f := fillTop * easeOut(tt/fillEnd)
	sy := (0.14 + f*(mugH-0.14-0.12)) * math.Cos(pitch)
	row := (p.top-sy)/p.scale + pxRim
	return pxW, row * 2
}

func (p *Player) advance(ts float64) {
	want := int(ts/stepDt + 1e-6)
	for ; p.steps < want; p.steps++ {
		rt := float64(p.steps) * stepDt
		dt := stepDt * warpRate(rt)
		tt := warp(rt)
		switch {
		case tt > 0.22 && tt < 0.62:
			p.acc += 260 * dt
		case tt >= 0.62:
			p.acc += 80 * dt
		}
		for p.acc >= 1 {
			p.acc--
			sx, sy := p.surface(tt)
			q := particle{x: sx + (p.rnd.f()-0.5)*22, y: sy - 1, born: tt, seed: p.rnd.f(), tgt: -1}
			if p.born < len(p.targets) {
				q.tgt = p.born
			}
			p.born++
			p.ps = append(p.ps, q)
		}
		for i := range p.ps {
			q := &p.ps[i]
			cx, cy := curl(q.x*0.045+q.seed, q.y*0.045-tt*0.9)
			q.x += cx * 16 * dt
			q.y += (-30*(0.8+0.4*q.seed) + cy*8) * dt
		}
	}
}

var bayer4 = [4][4]float64{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}

var brailleBit = [4][2]int{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

func (p *Player) drawSteam(cells []Cell, ts, mugA float64) []float64 {
	tw := warp(ts)
	level := make([]float64, len(Caption))
	const dw, dh = artW * 2, artH * 4
	field := make([]float64, dw*dh)
	splat := func(x, y, rad, w float64) {
		r := int(math.Ceil(rad * 2.5))
		for yy := int(y) - r; yy <= int(y)+r; yy++ {
			for xx := int(x) - r; xx <= int(x)+r; xx++ {
				if xx < 0 || yy < 0 || xx >= dw || yy >= dh {
					continue
				}
				dx, dy := float64(xx)+0.5-x, float64(yy)+0.5-y
				field[yy*dw+xx] += w * math.Exp(-(dx*dx+dy*dy)/(2*rad*rad))
			}
		}
	}
	for _, q := range p.ps {
		age := tw - q.born
		x, y, w := q.x, q.y, 0.0
		if q.tgt >= 0 {
			start := 0.28 + 0.1*q.seed
			sv := easeInOut((age - start) / 0.55)
			g := p.targets[q.tgt]
			x, y = q.x+(g.x-q.x)*sv, q.y+(g.y-q.y)*sv
			arrive := smooth(0, 0.18, age-start-0.55)
			level[g.cell] += arrive / perLetter
			w = 0.45 * smooth(0, 0.08, age) * (1 - arrive)
		} else {
			a := age / 1.1
			w = 0.4 * smooth(0, 0.1, a) * (1 - smooth(0.45, 1, a)) * smooth(capRow*4+5, capRow*4+14, y)
		}
		if w > 0.01 {
			splat(x, y, 0.55, w)
		}
	}
	cx0 := capCol()
	for cy := range artH {
		for cx := range artW {
			if p.px != nil && mugA > 0.05 && (p.px.a[2*cy*pxW+cx] > 0.05 || p.px.a[(2*cy+1)*pxW+cx] > 0.05) {
				continue
			}
			if cy == capRow && cx >= cx0 && cx < cx0+len(Caption) {
				i := cx - cx0
				if Caption[i] == ' ' || level[i] > 0.45 {
					continue
				}
			}
			bits, sum, peak := 0, 0.0, 0.0
			for r := range 4 {
				for c := range 2 {
					x, y := cx*2+c, cy*4+r
					v := clamp(field[y*dw+x], 0, 1)
					sum += v
					peak = math.Max(peak, v)
					if v > (bayer4[y&3][x&3]+0.5)/16*0.9+0.05 {
						bits |= brailleBit[r][c]
					}
				}
			}
			if bits == 0 {
				continue
			}
			x, y := artX+cx, artY+cy
			k := clamp(0.35+0.9*peak, 0, 1)
			if p.st.ASCII || p.st.Colors16 {
				g := "."
				if sum > 2.2 {
					g = ":"
				}
				if sum > 4 {
					g = ";"
				}
				fg := p.out(mix(p.card, p.steam, k))
				if p.st.Colors16 {
					fg = p.st.ANSI[8]
					if peak > 0.7 {
						fg = p.st.ANSI[7]
					}
				}
				p.set(cells, x, y, Cell{Glyph: g, Fg: fg})
				continue
			}
			p.set(cells, x, y, Cell{Glyph: string(rune(0x2800 + bits)), Fg: p.out(mix(p.card, p.steam, k))})
		}
	}
	return level
}

func (p *Player) drawWords(cells []Cell, level []float64) {
	cx := capCol()
	for i, ch := range Caption {
		if ch == ' ' || level[i] <= 0.45 {
			continue
		}
		v := smooth(0.45, 1, level[i])
		fg := p.out(mix(p.card, p.text, 0.35+0.65*v))
		if p.st.Colors16 {
			fg = p.st.ANSI[15]
		}
		p.set(cells, artX+cx+i, artY+capRow, Cell{Glyph: string(ch), Fg: fg, Bold: true})
	}
}

func (p *Player) drawSub(cells []Cell, ts float64) {
	k := smooth(1.5, 1.9, ts)
	if k <= 0 || p.st.Sub == "" {
		return
	}
	fg := p.out(mix(p.card, p.dim, k))
	if p.st.Colors16 {
		if k < 0.5 {
			return
		}
		fg = p.st.ANSI[7]
	}
	x := (W - len([]rune(p.st.Sub))) / 2
	for i, r := range []rune(p.st.Sub) {
		p.set(cells, x+i, subRow, Cell{Glyph: string(r), Fg: fg})
	}
}

func warp(t float64) float64 {
	if t <= motion-slowFor {
		return t
	}
	u := clamp((t-(motion-slowFor))/slowFor, 0, 1)
	return motion - slowFor + slowFor*(u-u*u/2)
}

func warpRate(t float64) float64 { return 1 - clamp((t-(motion-slowFor))/slowFor, 0, 1) }

func clamp(v, a, b float64) float64 { return math.Max(a, math.Min(b, v)) }

func smooth(a, b, x float64) float64 {
	t := clamp((x-a)/(b-a), 0, 1)
	return t * t * (3 - 2*t)
}

func easeOut(t float64) float64 {
	t = clamp(t, 0, 1)
	u := 1 - t
	return 1 - u*u*u
}

func easeInOut(t float64) float64 {
	t = clamp(t, 0, 1)
	if t < 0.5 {
		return 4 * t * t * t
	}
	u := -2*t + 2
	return 1 - u*u*u/2
}

type rng struct{ s uint64 }

func (r *rng) f() float64 {
	r.s ^= r.s << 13
	r.s ^= r.s >> 7
	r.s ^= r.s << 17
	return float64(r.s>>11) / float64(1<<53)
}

func workers() int { return min(max(runtime.GOMAXPROCS(0)/2, 1), 4) }

func parallelRows(n int, f func(y int)) {
	var wg sync.WaitGroup
	var next atomic.Int32
	for range workers() {
		wg.Go(func() {
			for {
				y := int(next.Add(1)) - 1
				if y >= n {
					return
				}
				f(y)
			}
		})
	}
	wg.Wait()
}
