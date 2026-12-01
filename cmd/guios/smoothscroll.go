package main

import (
	"math"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

type smoothScroll struct {
	ui.ScrollState

	target, shown      float64
	samples            [8]scrollSample
	n                  int
	glideFrom, glideTo float64
	glideAt            time.Time
	gliding            bool
	easedAt            time.Time
	lastY              float32
}

var scrollTrace func(y float32)

type scrollSample struct {
	at time.Time
	to float64
}

const (
	resampleLag = 9 * time.Millisecond
	notchGlide  = 150 * time.Millisecond
	fitWindow   = 50 * time.Millisecond
	easeTime    = 12 * time.Millisecond
)

func (s *smoothScroll) track(c *ui.Context, e ui.Element) ui.Element {
	s.step(c)
	return e.HandleInput(func(ev ui.InputEvent) bool { return s.input(c, ev) }).TrackScroll(&s.ScrollState)
}

func (s *smoothScroll) input(c *ui.Context, ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll || ev.Mods&(ui.Shift|ui.Ctrl|ui.Cmd) != 0 {
		return false
	}
	now := ev.Time
	if ev.DX == 0 && ev.DY == 0 {
		return true
	}
	if math.Abs(float64(ev.DX)) > math.Abs(float64(ev.DY)) {
		return false
	}
	dy := float64(ev.DY)
	s.target += dy
	if ev.Precise {
		if s.gliding {
			s.gliding = false
		}
		if s.n == len(s.samples) {
			copy(s.samples[:], s.samples[1:])
			s.n--
		}
		s.samples[s.n] = scrollSample{now, s.target}
		s.n++
		return true
	}
	s.n = 0
	if c.Preferences().ReduceMotion {
		s.shown = s.target
		s.Y += float32(dy)
		return true
	}
	s.glideFrom, s.glideTo, s.glideAt, s.gliding = s.at(now), s.target, now, true
	return true
}

func (s *smoothScroll) at(now time.Time) float64 {
	switch {
	case s.gliding:
		k := float64(now.Sub(s.glideAt)) / float64(notchGlide)
		if k >= 1 {
			s.gliding = false
			return s.glideTo
		}
		s.glideTo = s.target
		return s.glideFrom + (s.glideTo-s.glideFrom)*(1-(1-k)*(1-k)*(1-k))
	case s.n > 0:
		return s.resample(now)
	}
	return s.target
}

func (s *smoothScroll) resample(now time.Time) float64 {
	last := s.samples[s.n-1]
	when := now.Add(-resampleLag)
	if when.Sub(last.at) > 2*resampleLag || s.n < 2 {
		return s.shown + (s.target-s.shown)*(1-math.Exp(-float64(now.Sub(s.easedAt))/float64(easeTime)))
	}
	var n, st, sx, stt, stx float64
	for i := s.n - 1; i >= 0 && last.at.Sub(s.samples[i].at) <= fitWindow; i-- {
		t := s.samples[i].at.Sub(last.at).Seconds()
		x := s.samples[i].to
		n, st, sx, stt, stx = n+1, st+t, sx+x, stt+t*t, stx+t*x
	}
	q := when.Sub(last.at).Seconds()
	to := sx / n
	if d := n*stt - st*st; n >= 2 && d > 1e-12 {
		b := (n*stx - st*sx) / d
		to = (sx-b*st)/n + b*q
	}
	lo, hi := min(s.shown, s.target), max(s.shown, s.target)
	return max(lo, min(to, hi))
}

func (s *smoothScroll) step(c *ui.Context) {
	if s.Y != s.lastY && (s.Y <= 0 || s.Y >= s.MaxY) {
		s.gliding, s.n = false, 0
		s.target = s.shown
	}
	if s.shown == s.target && !s.gliding {
		s.lastY = s.Y
		return
	}
	now := c.Now()
	to := s.at(now)
	if math.Abs(s.target-to) < 0.05 && !s.gliding {
		to = s.target
	}
	s.Y = max(s.Y+float32(to-s.shown), 0)
	s.shown, s.easedAt = to, now
	if scrollTrace != nil {
		scrollTrace(s.Y)
	}
	s.lastY = s.Y
	if s.shown != s.target || s.gliding {
		c.AnimationFrame()
	}
}
