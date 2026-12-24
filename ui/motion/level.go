package motion

import "time"

// Level is how much motion a person wants.
type Level uint8

const (
	// Off draws every change in one frame.
	Off Level = iota
	// Basic keeps soft transitions without moving anything: a slide, wipe
	// or scale becomes a fade of the same length.
	Basic
	// Full is all motion.
	Full
)

// String names the level.
func (l Level) String() string {
	switch l {
	case Off:
		return "off"
	case Basic:
		return "basic"
	}
	return "full"
}

// Duration tokens.
const (
	Fast = 120 * time.Millisecond
	Base = 180 * time.Millisecond
	Slow = 280 * time.Millisecond
)

// Span is how long a thing that comes and goes takes to enter and to leave.
type Span struct {
	In, Out time.Duration
}

// Overlay motion tokens. Every kit overlay takes its times from one of
// these: an enter eases out, an exit eases in.
var (
	DialogSpan  = Span{In: 160 * time.Millisecond, Out: 120 * time.Millisecond}
	SheetSpan   = Span{In: 240 * time.Millisecond, Out: 180 * time.Millisecond}
	PopoverSpan = Span{In: 140 * time.Millisecond, Out: 100 * time.Millisecond}
	ToastSpan   = Span{In: 220 * time.Millisecond, Out: 160 * time.Millisecond}
)

// Presence is a presence that enters in s.In on OutCubic and leaves in
// s.Out on Exit.
func (s Span) Presence() Presence {
	return Presence{Dur: s.In, Ease: OutCubic, ExitDur: s.Out, ExitEase: Exit}
}

// Dur is d at this level: zero when motion is off.
func (l Level) Dur(d time.Duration) time.Duration {
	if l == Off {
		return 0
	}
	return d
}

// Frame is how a mover draws at one moment: how far along its path it is,
// and how opaque.
type Frame struct {
	// Pos is progress along the path, 0 at the start and 1 at the end.
	Pos float64
	// Alpha is opacity, 0 to 1.
	Alpha float64
}

// Mover maps the progress t of a moving thing (slide, wipe, scale) to how it
// draws at this level. Full moves it and fades it with the same progress.
// Basic leaves it at its end and only fades it. Off shows the end at once.
func (l Level) Mover(t float64) Frame {
	t = clamp01(t)
	switch l {
	case Off:
		return Frame{Pos: 1, Alpha: 1}
	case Basic:
		return Frame{Pos: 1, Alpha: t}
	}
	return Frame{Pos: t, Alpha: t}
}

// Fade maps the progress t of a fade. A fade is kept at Basic.
func (l Level) Fade(t float64) float64 {
	if l == Off {
		return 1
	}
	return clamp01(t)
}

func clamp01(t float64) float64 {
	if t != t || t < 0 {
		return 0
	}
	return min(t, 1)
}
