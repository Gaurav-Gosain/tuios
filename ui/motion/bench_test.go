package motion

import (
	"testing"
	"time"
)

var sinkF float64

func BenchmarkSpringStep(b *testing.B) {
	for _, tc := range []struct {
		name string
		k, c float64
	}{{"under", 380, 32}, {"critical", 400, 40}, {"over", 100, 60}} {
		b.Run(tc.name, func(b *testing.B) {
			s := Spring{Target: 1, Stiffness: tc.k, Damping: tc.c}
			b.ReportAllocs()
			for b.Loop() {
				s.Pos, s.Vel = 0, 0
				s.Step(FrameFocused)
				sinkF = s.Pos
			}
		})
	}
}

func BenchmarkPresenceValue(b *testing.B) {
	p := Presence{Dur: Fast, Ease: OutCubic}
	p.Show(t0)
	now := t0.Add(40 * time.Millisecond)
	b.ReportAllocs()
	for b.Loop() {
		sinkF = p.Value(now)
	}
}

func BenchmarkTweenAt(b *testing.B) {
	tw := Tween{To: 1, Start: t0, Dur: Base, Ease: InOutCubic}
	now := t0.Add(60 * time.Millisecond)
	b.ReportAllocs()
	for b.Loop() {
		sinkF = tw.At(now)
	}
}

// BenchmarkClockFrame is the scheduling cost of one frame with 32 moving values.
func BenchmarkClockFrame(b *testing.B) {
	var c Clock
	tws := make([]Tween, 32)
	for i := range tws {
		tws[i] = Tween{To: 1, Start: t0.Add(time.Duration(i) * time.Millisecond), Dur: Base}
	}
	now := t0.Add(50 * time.Millisecond)
	b.ReportAllocs()
	for b.Loop() {
		c.Begin(now)
		for i := range tws {
			c.Want(tws[i].Next(now))
		}
		_, _, _ = c.End()
	}
}
