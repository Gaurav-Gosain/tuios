package main

import (
	"math"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

const (
	needPeriod = 1600 * time.Millisecond
	needLow    = 0.55
	needRate   = 20
	needCycles = 4
)

var needFrom time.Time

var windowKey = func(c *ui.Context) bool { return c.WindowActive() }

func needPulses(c *ui.Context) bool { return !motionStill && windowKey(c) }

func needAlpha(d time.Duration) float32 {
	t := float64(d%needPeriod) / float64(needPeriod)
	return float32((1+needLow)/2 + (1-needLow)/2*math.Cos(2*math.Pi*t))
}

func needPulse(p *ui.Painter, on bool) float32 {
	if !on {
		return 1
	}
	d := p.Now().Sub(needFrom)
	if d < 0 || d >= needCycles*needPeriod {
		return 1
	}
	p.AnimationFrameRate(needRate)
	return needAlpha(d)
}

func (a *App) notePulse(c *ui.Context) {
	key, n := windowKey(c), 0
	for i := range a.st.Sessions {
		for j := range a.st.Sessions[i].Panes {
			if st, _, _ := a.paneMark(&a.st.Sessions[i].Panes[j]); st == proto.Waiting {
				n++
			}
		}
	}
	if key && (!a.need.key || n > a.need.n) {
		needFrom = c.Now()
	}
	a.need.key, a.need.n = key, n
}

func needDot(c *ui.Context, pal *palette, size float32) ui.Element {
	on := needPulses(c)
	col := pal.attention
	return ui.Box(c).Size(size, size).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		var dot ui.Path
		dot.Circle(r.X+r.W/2, r.Y+r.H/2, min(r.W, r.H)/2)
		p.FillPath(&dot, col.Alpha(needPulse(p, on)))
	})
}
