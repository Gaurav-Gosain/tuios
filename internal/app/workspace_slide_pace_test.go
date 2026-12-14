package app

import (
	"math"
	"slices"
	"testing"
	"time"
)

// TestSlideStepsAreEvenInTime: a slide moves only on its frame ticks, and each
// tick shows the offset for its slot on the frame grid. Late or early ticks
// do not change the steps, and a frame drawn between ticks for another reason
// shows the offset of the last tick. The first frame already moves by a full
// frame step, and every later step is smaller or equal: the cubic ease out
// sampled at even times.
//
// NEGATIVE CONTROL: with the offset taken from the raw clock at each draw, the
// first frame lands 1 to 6 ms after the key and moves a few cells, the next one
// jumps by four times that, and tick jitter changes the steps from run to run.
func TestSlideStepsAreEvenInTime(t *testing.T) {
	const (
		frame = time.Second / 60
		dur   = 200 * time.Millisecond
		width = 136
	)
	start := time.Unix(1_000_000, 0)
	offset := func(s *workspaceSlide) int {
		e, _ := s.progress()
		return int(math.Round(e * width))
	}
	offsets := func(first time.Duration, late func(k int) time.Duration) []int {
		s := workspaceSlide{start: start, dur: dur, frame: frame}
		s.advance(start.Add(first))
		moved := []int{offset(&s)}
		for k := 1; k < 40; k++ {
			at := start.Add(time.Duration(k)*frame + late(k))
			s.advance(at)
			if _, done := s.progress(); done {
				return moved
			}
			x := offset(&s)
			s.advance(start)
			if between := offset(&s); between != x {
				t.Fatalf("ASSERTION: a draw between ticks moved the slide from %d to %d", x, between)
			}
			moved = append(moved, x)
		}
		t.Fatal("ASSERTION: the slide did not end")
		return nil
	}
	even := offsets(time.Millisecond, func(int) time.Duration { return 2 * time.Millisecond })
	jitter := []time.Duration{6, -5, 5, 8, -4, 2, -6, 7, 3, -6, 4, 8, -5}
	shaky := offsets(6*time.Millisecond, func(k int) time.Duration { return jitter[k%len(jitter)] * time.Millisecond })
	if !slices.Equal(even, shaky) {
		t.Errorf("ASSERTION: tick jitter changed the offsets: %v, want %v", shaky, even)
	}
	if want := int(dur / frame); len(even) < want-1 || len(even) > want {
		t.Errorf("ASSERTION: %d frames for a %v slide at %v, want about %d", len(even), dur, frame, want)
	}
	prev, step := 0, width
	for i, x := range even {
		d := x - prev
		if d < 0 || d > step {
			t.Fatalf("ASSERTION: step %d is %d cells after a step of %d, offsets %v", i, d, step, even)
		}
		prev, step = x, d
	}
	if even[0] < width/6 {
		t.Errorf("ASSERTION: the first frame moves %d of %d cells, want a full frame step", even[0], width)
	}
}
