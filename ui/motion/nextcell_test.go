package motion

import (
	"math"
	"testing"
	"time"
)

// Once NextCell stops asking for frames, the free spring must never round to
// another cell.
func TestNextCellStopsOnlyWhenTheCellIsFinal(t *testing.T) {
	t0 := time.Unix(0, 0)
	for _, preset := range []Spring{Snappy, Soft} {
		for _, scale := range []float64{1, 2, 7.5, 40} {
			for _, from := range []float64{0, 0.3, 1, 3, 17.2, -5} {
				for _, to := range []float64{0, 1, 2.6, 12, -3} {
					s := NewSpring(preset, from)
					s.Target = to
					s.Update(t0)
					now, frames := t0, 0
					for {
						now = now.Add(FrameFocused)
						s.Update(now)
						frames++
						free := s
						if _, ok := s.NextCell(now, scale); ok {
							continue
						}
						want := math.Round(to * scale)
						if got := math.Round(s.Pos * scale); got != want {
							t.Fatalf("settled on cell %v, want %v", got, want)
						}
						for range 3000 {
							free.Step(time.Millisecond)
							if got := math.Round(free.Pos * scale); got != want {
								t.Fatalf("%v->%v scale %v: stopped at frame %d, but the spring reached cell %v, want %v", from, to, scale, frames, got, want)
							}
						}
						break
					}
				}
			}
		}
	}
}

func TestNextCellStopsBeforeNext(t *testing.T) {
	t0 := time.Unix(0, 0)
	count := func(next func(*Spring, time.Time) bool) int {
		s := NewSpring(Snappy, 0)
		s.Target = 1
		s.Update(t0)
		n := 0
		for now := t0.Add(FrameFocused); next(&s, now); now = now.Add(FrameFocused) {
			s.Update(now)
			n++
		}
		return n
	}
	cells := count(func(s *Spring, now time.Time) bool { _, ok := s.NextCell(now, 1); return ok })
	all := count(func(s *Spring, now time.Time) bool { _, ok := s.Next(now); return ok })
	if cells*3 > all {
		t.Fatalf("a one cell move takes %d frames with NextCell, %d with Next", cells, all)
	}
}
