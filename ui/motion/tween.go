package motion

import (
	"math"
	"time"
)

// Ease is an easing curve. It is a comparable value, so two motions with the
// same curve compare equal.
type Ease uint8

const (
	Linear Ease = iota
	OutCubic
	InOutCubic
	OutQuart
	// Exit starts at half speed and speeds up, with no tail: the curve for
	// a thing that leaves.
	Exit
)

// At is the curve at t, 0 to 1.
func (e Ease) At(t float64) float64 {
	t = clamp01(t)
	switch e {
	case OutCubic:
		u := 1 - t
		return 1 - u*u*u
	case InOutCubic:
		if t < 0.5 {
			return 4 * t * t * t
		}
		u := -2*t + 2
		return 1 - u*u*u/2
	case OutQuart:
		return 1 - math.Pow(1-t, 4)
	case Exit:
		return t * (1 + t) / 2
	}
	return t
}

// Tween goes from From to To over Dur, starting at Start.
type Tween struct {
	From, To float64
	Start    time.Time
	Dur      time.Duration
	Ease     Ease
}

// Progress is the eased progress at now, 0 to 1.
func (t Tween) Progress(now time.Time) float64 {
	if t.Dur <= 0 {
		return 1
	}
	return t.Ease.At(float64(now.Sub(t.Start)) / float64(t.Dur))
}

// At is the value at now.
func (t Tween) At(now time.Time) float64 {
	return t.From + (t.To-t.From)*t.Progress(now)
}

// Done reports whether the tween has ended by now.
func (t Tween) Done(now time.Time) bool { return !now.Before(t.Start.Add(t.Dur)) }

// Next is when the tween needs its next frame: now while it runs, its start
// while it waits for a delay.
func (t Tween) Next(now time.Time) (time.Time, bool) {
	if t.Done(now) {
		return time.Time{}, false
	}
	if now.Before(t.Start) {
		return t.Start, true
	}
	return now, true
}
