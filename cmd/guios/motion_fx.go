package main

import (
	"math"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

const (
	needPeriod = 1600 * time.Millisecond
	needLow    = 0.55
	needRate   = 30
)

var motionEpoch = time.Now()

var windowKey = func(c *ui.Context) bool { return c.WindowActive() }

func needPulses(c *ui.Context) bool { return !motionStill && windowKey(c) }

func needAlpha(now time.Time) float32 {
	t := float64(now.Sub(motionEpoch)%needPeriod) / float64(needPeriod)
	return float32((1+needLow)/2 + (1-needLow)/2*math.Cos(2*math.Pi*t))
}

func needPulse(p *ui.Painter, on bool) float32 {
	if !on {
		return 1
	}
	p.AnimationFrameRate(needRate)
	return needAlpha(p.Now())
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
