// Package celebrate draws a burst of confetti over the window, as when
// the user asks for it or a big piece of work lands.
package celebrate

import (
	"math"
	"math/rand/v2"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

const (
	gravity  = 900.0
	drag     = 1.6
	stillFor = 700 * time.Millisecond
	maxParts = 400
)

type confetto struct {
	born           time.Time
	life           time.Duration
	x0, y0, vx, vy float64
	wobble, freq   float64
	phase, spin    float64
	size           float64
	shape, ink     int
}

// Party holds the confetti in the air. It draws nothing and asks for no
// frames while no confetti is in the air.
type Party struct {
	// Live tells whether confetti is in the air.
	Live  *ui.Signal[bool]
	parts []confetto
	big   bool
	ctx   *ui.Context
	rand  *rand.Rand
}

// New returns a party with no confetti.
func New() *Party {
	return &Party{Live: ui.NewSignal(false), rand: rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))}
}

// Start throws confetti from the middle of the window. A big one throws
// more, from three places.
func (p *Party) Start(big bool) {
	p.big = big
	p.parts = p.parts[:0]
	p.Live.Set(false)
	p.Live.Set(true)
}

func (p *Party) throw(now time.Time, w, h float64, still bool) {
	x, y := w/2, h/2
	burst := func(cx float64, n int, spread float64, delay time.Duration) {
		for range n {
			if len(p.parts) >= maxParts {
				return
			}
			r := p.rand
			ang := -math.Pi/2 + (r.Float64()-0.5)*spread
			speed := 380 + r.Float64()*520
			c := confetto{
				born: now.Add(delay), life: time.Duration(1800+r.IntN(1000)) * time.Millisecond,
				x0: cx + (r.Float64()-0.5)*w*0.04, y0: y,
				vx: math.Cos(ang) * speed, vy: math.Sin(ang) * speed,
				wobble: 6 + r.Float64()*10, freq: 4 + r.Float64()*6, phase: r.Float64() * 2 * math.Pi,
				spin: 3 + r.Float64()*6, size: 5 + r.Float64()*4, shape: r.IntN(3), ink: r.IntN(6),
			}
			if still {
				c.vx, c.vy, c.life, c.shape = 0, 0, stillFor, 2
				c.x0 += (r.Float64() - 0.5) * w * 0.25
				c.y0 += (r.Float64() - 0.5) * 160
			}
			p.parts = append(p.parts, c)
		}
	}
	n := 90
	if p.big {
		n = 180
	}
	if still {
		n = 24
	}
	burst(x, n, math.Pi*0.9, 0)
	if p.big && !still {
		burst(x-w*0.15, n/2, math.Pi*0.6, 250*time.Millisecond)
		burst(x+w*0.15, n/2, math.Pi*0.6, 400*time.Millisecond)
	}
}

func inks() [6]s.Color {
	return [6]s.Color{theme.Accent(), theme.Accent().Mix(theme.Ok(), 0.5), theme.Ok(), theme.Work(), theme.Err(), theme.Text()}
}

var layer = s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))

// View draws the confetti while it is in the air. Call it once in the
// window's view.
func (p *Party) View() {
	p.ctx = ui.Current()
	ui.Show(p.Live, func() {
		ui.Overlay(func() {
			ui.Box().Style(layer).PassThrough(true).Label("Celebration").Draw(p.draw)
		})
	})
}

func (p *Party) draw(pt *ui.Painter, r ui.Rect) {
	now := pt.Now()
	if len(p.parts) == 0 {
		p.throw(now, float64(r.W), float64(r.H), pt.ReduceMotion())
	}
	col := inks()
	alive := false
	for _, q := range p.parts {
		age := now.Sub(q.born)
		if age > q.life {
			continue
		}
		alive = true
		if age < 0 {
			continue
		}
		t := age.Seconds()
		decay := (1 - math.Exp(-drag*t)) / drag
		x := q.x0 + q.vx*decay + q.wobble*math.Sin(q.freq*t+q.phase)
		y := q.y0 + q.vy*decay + gravity/drag*(t-decay)
		if q.vx == 0 && q.vy == 0 {
			x, y = q.x0, q.y0
		}
		x, y = x+float64(r.X), y+float64(r.Y)
		fade := 1 - math.Max(0, t-q.life.Seconds()*0.6)/(q.life.Seconds()*0.4)
		ink := col[q.ink]
		ink.A = uint8(float64(ink.A) * math.Max(0, math.Min(1, fade)))
		sz := q.size
		switch q.shape {
		case 0:
			h := sz * 1.8 * math.Abs(math.Cos(q.spin*t+q.phase))
			pt.Fill(ui.Rect{X: float32(x - sz/3), Y: float32(y - h/2), W: float32(sz / 1.5), H: float32(math.Max(1, h))}, ink, 1)
		case 1:
			w := sz * math.Abs(math.Sin(q.spin*t+q.phase))
			pt.Fill(ui.Rect{X: float32(x - w/2), Y: float32(y - sz/2), W: float32(math.Max(1, w)), H: float32(sz)}, ink, 1.5)
		default:
			sparkle(pt, float32(x), float32(y), float32(sz*1.1), ink)
		}
	}
	if alive {
		pt.RepaintNext()
		return
	}
	p.parts = p.parts[:0]
	if c := p.ctx; c != nil {
		c.Post(func() { p.Live.Set(false) })
	}
}

func sparkle(p *ui.Painter, x, y, r float32, ink s.Color) {
	for _, d := range [][2]float32{{r, r * 0.28}, {r * 0.28, r}} {
		path := &ui.Path{}
		path.MoveTo(x, y-d[0]).LineTo(x+d[1], y).LineTo(x, y+d[0]).LineTo(x-d[1], y).Close()
		p.FillPath(path, ink)
	}
}
