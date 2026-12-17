package motion

import (
	"math"
	"time"
)

// Spring is a damped spring of unit mass, moving Pos toward Target. It is
// solved in closed form for every damping regime, so a step of any length is
// exact, and changing Target keeps the velocity.
type Spring struct {
	Pos, Vel, Target   float64
	Stiffness, Damping float64
	last               time.Time
}

// Spring presets: Snappy for selection bars and splits, Soft for scrolling.
var (
	Snappy = Spring{Stiffness: 380, Damping: 32}
	Soft   = Spring{Stiffness: 170, Damping: 26}
)

const (
	restPos = 1e-3
	restVel = 1e-2
)

// NewSpring is a preset placed at pos with nothing to do.
func NewSpring(preset Spring, pos float64) Spring {
	preset.Pos, preset.Target, preset.Vel = pos, pos, 0
	preset.last = time.Time{}
	return preset
}

// Settled reports whether the spring is at rest on its target.
func (s *Spring) Settled() bool {
	return math.Abs(s.Pos-s.Target) < restPos && math.Abs(s.Vel) < restVel
}

// Step advances the spring by dt. It snaps to the target once settled.
func (s *Spring) Step(dt time.Duration) {
	if dt <= 0 || s.Settled() {
		s.snap()
		return
	}
	x, v := advance(s.Pos-s.Target, s.Vel, s.Stiffness, s.Damping, dt.Seconds())
	s.Pos, s.Vel = s.Target+x, v
	s.snap()
}

// Update advances the spring to now. The first call only records the time.
func (s *Spring) Update(now time.Time) {
	if !s.last.IsZero() {
		s.Step(now.Sub(s.last))
	}
	s.last = now
}

// Next is when the spring needs its next frame: now while it moves.
func (s *Spring) Next(now time.Time) (time.Time, bool) {
	if s.Settled() {
		return time.Time{}, false
	}
	return now, true
}

// NextCell is Next for a spring drawn rounded to whole cells, with scale
// cells to one unit of Pos. The spring's energy only falls, so it never
// again strays further from its target than reach. Once no position within
// reach rounds to another cell than the target, the spring settles on its
// target and asks for no more frames.
func (s *Spring) NextCell(now time.Time, scale float64) (time.Time, bool) {
	if s.Settled() {
		return time.Time{}, false
	}
	if s.Stiffness > 0 && scale > 0 {
		x := s.Pos - s.Target
		reach := math.Sqrt(x*x+s.Vel*s.Vel/s.Stiffness) * scale
		t := s.Target * scale
		c := math.Round(t)
		const margin = 1e-6
		if t+reach < c+0.5-margin && t-reach > c-0.5+margin {
			s.Pos, s.Vel = s.Target, 0
			return time.Time{}, false
		}
	}
	return now, true
}

func (s *Spring) snap() {
	if s.Settled() {
		s.Pos, s.Vel = s.Target, 0
	}
}

func advance(x0, v0, k, c, t float64) (x, v float64) {
	if k <= 0 || !finite(x0) || !finite(v0) || !finite(t) {
		return 0, 0
	}
	c = max(c, 0)
	w0 := math.Sqrt(k)
	zeta := c / (2 * w0)
	switch {
	case math.Abs(zeta-1) < 1e-6:
		a, b := x0, v0+w0*x0
		e := math.Exp(-w0 * t)
		return (a + b*t) * e, (b - w0*(a+b*t)) * e
	case zeta < 1:
		wd := w0 * math.Sqrt(1-zeta*zeta)
		a, b := x0, (v0+zeta*w0*x0)/wd
		e := math.Exp(-zeta * w0 * t)
		sn, cs := math.Sincos(wd * t)
		x = e * (a*cs + b*sn)
		v = e * ((b*wd-zeta*w0*a)*cs - (a*wd+zeta*w0*b)*sn)
		return x, v
	default:
		r := w0 * math.Sqrt(zeta*zeta-1)
		r1, r2 := -zeta*w0+r, -zeta*w0-r
		c1 := (v0 - r2*x0) / (r1 - r2)
		c2 := x0 - c1
		e1, e2 := math.Exp(r1*t), math.Exp(r2*t)
		return c1*e1 + c2*e2, c1*r1*e1 + c2*r2*e2
	}
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }
