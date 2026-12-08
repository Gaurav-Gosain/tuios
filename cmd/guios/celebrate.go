package main

import (
	"math"
	"math/rand/v2"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

const (
	confettiGravity  = 900.0
	confettiDrag     = 1.6
	confettiStillFor = 700 * time.Millisecond
	confettiMax      = 400
)

type confetto struct {
	born           time.Time
	life           time.Duration
	x0, y0, vx, vy float64
	x, y           float64
	wobble, freq   float64
	phase, spin    float64
	size           float64
	shape          int
	ink            ui.Color
	still          bool
}

type celebration struct {
	parts     []confetto
	at        time.Time
	want, big bool
}

func (a *App) celebrate(big bool) {
	a.party.want, a.party.big = true, big
	a.invalidate()
}

func (a *App) startCelebration(c *ui.Context, pal *palette) {
	a.party.want = false
	ww, wh := c.Size()
	x, y, w := float64(ww)/2, float64(wh)/2, float64(ww)*0.5
	if s := a.session(a.selected); s != nil {
		if id := a.focusOf(s); id != "" {
			if b := a.paneRef(id).Bounds(c); b.W > 0 {
				x, y, w = float64(b.X+b.W/2), float64(b.Y+b.H/2), float64(b.W)
			}
		}
	}
	still := a.calm || c.Preferences().ReduceMotion
	inks := []ui.Color{pal.accent, pal.attention, pal.done, pal.work, pal.danger, pal.text}
	now := c.Now()
	burst := func(cx, cy float64, n int, spread float64, delay time.Duration) {
		for range n {
			if len(a.party.parts) >= confettiMax {
				return
			}
			ang := -math.Pi/2 + (rand.Float64()-0.5)*spread
			speed := 380 + rand.Float64()*520
			if still {
				speed = 0
			}
			p := confetto{
				born: now.Add(delay), life: time.Duration(1800+rand.IntN(1000)) * time.Millisecond,
				x0: cx + (rand.Float64()-0.5)*w*0.08, y0: cy,
				vx: math.Cos(ang) * speed, vy: math.Sin(ang) * speed,
				wobble: 6 + rand.Float64()*10, freq: 4 + rand.Float64()*6, phase: rand.Float64() * 2 * math.Pi,
				spin: 3 + rand.Float64()*6, size: 5 + rand.Float64()*4,
				shape: rand.IntN(3), ink: inks[rand.IntN(len(inks))], still: still,
			}
			if still {
				p.life = confettiStillFor
				p.x0 += (rand.Float64() - 0.5) * w * 0.5
				p.y0 += (rand.Float64() - 0.5) * 160
				p.shape = 2
			}
			p.x, p.y = p.x0, p.y0
			a.party.parts = append(a.party.parts, p)
		}
	}
	n := 90
	if a.party.big {
		n = 180
	}
	if still {
		n = 24
	}
	burst(x, y, n, math.Pi*0.9, 0)
	if a.party.big && !still {
		burst(x-w*0.3, y, n/2, math.Pi*0.6, 250*time.Millisecond)
		burst(x+w*0.3, y, n/2, math.Pi*0.6, 400*time.Millisecond)
	}
	a.party.at = now
}

func (a *App) stepCelebration(now time.Time) {
	live := a.party.parts[:0]
	for _, p := range a.party.parts {
		age := now.Sub(p.born)
		if age > p.life {
			continue
		}
		if age > 0 && !p.still {
			t := age.Seconds()
			k := confettiDrag
			decay := (1 - math.Exp(-k*t)) / k
			p.x = p.x0 + p.vx*decay + p.wobble*math.Sin(p.freq*t+p.phase)
			p.y = p.y0 + p.vy*decay + confettiGravity/k*(t-decay)
		}
		live = append(live, p)
	}
	a.party.parts = live
}

func (a *App) celebrationView(c *ui.Context, pal *palette) {
	if a.party.want {
		a.startCelebration(c, pal)
	}
	if len(a.party.parts) == 0 {
		return
	}
	now := c.Now()
	a.stepCelebration(now)
	if len(a.party.parts) == 0 {
		return
	}
	c.AnimationFrame()
	parts := a.party.parts
	ui.Overlay(c.Key("celebrate"), func() {
		ui.Column(c.Key("confetti")).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().
			Label(celebrateLabel).DrawOver(func(p *ui.Painter, _ ui.Rect) {
			for _, q := range parts {
				age := now.Sub(q.born)
				if age < 0 {
					continue
				}
				fade := 1 - math.Max(0, age.Seconds()-q.life.Seconds()*0.6)/(q.life.Seconds()*0.4)
				ink := q.ink.Alpha(float32(math.Max(0, math.Min(1, fade))))
				t := age.Seconds()
				s := q.size
				switch q.shape {
				case 0:
					h := s * 1.8 * math.Abs(math.Cos(q.spin*t+q.phase))
					p.Fill(ui.Rect{X: float32(q.x - s/3), Y: float32(q.y - h/2), W: float32(s / 1.5), H: float32(math.Max(1, h))}, ink, 1)
				case 1:
					w := s * math.Abs(math.Sin(q.spin*t+q.phase))
					p.Fill(ui.Rect{X: float32(q.x - w/2), Y: float32(q.y - s/2), W: float32(math.Max(1, w)), H: float32(s)}, ink, 1.5)
				default:
					sparkle(p, float32(q.x), float32(q.y), float32(s*1.1), ink)
				}
			}
		})
	})
}

func sparkle(p *ui.Painter, x, y, r float32, ink ui.Color) {
	for _, d := range [][2]float32{{r, r * 0.28}, {r * 0.28, r}} {
		path := &ui.Path{}
		path.MoveTo(x, y-d[0])
		path.LineTo(x+d[1], y)
		path.LineTo(x, y+d[0])
		path.LineTo(x-d[1], y)
		path.Close()
		p.FillPath(path, ink)
	}
}

const celebrateLabel = "Celebration"
