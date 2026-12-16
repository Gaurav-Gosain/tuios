package motion

import "time"

// Sequence runs one tween per item of a list, each Stagger after the one
// before, all after Delay: a list whose rows come in one after another.
type Sequence struct {
	Start   time.Time
	Delay   time.Duration
	Stagger time.Duration
	Dur     time.Duration
	Ease    Ease
	N       int
}

func (s Sequence) item(i int) Tween {
	i = max(0, min(i, s.N-1))
	return Tween{From: 0, To: 1, Start: s.Start.Add(s.Delay + time.Duration(i)*s.Stagger), Dur: s.Dur, Ease: s.Ease}
}

// At is the eased progress of item i at now, 0 to 1.
func (s Sequence) At(i int, now time.Time) float64 {
	if s.N <= 0 {
		return 1
	}
	return s.item(i).Progress(now)
}

// End is when the last item ends.
func (s Sequence) End() time.Time {
	if s.N <= 0 {
		return s.Start
	}
	return s.item(s.N - 1).Start.Add(s.Dur)
}

// Done reports whether every item has ended by now.
func (s Sequence) Done(now time.Time) bool { return !now.Before(s.End()) }

// Next is when the sequence needs its next frame: now while an item moves,
// the first start while all wait for the delay.
func (s Sequence) Next(now time.Time) (time.Time, bool) {
	if s.Done(now) {
		return time.Time{}, false
	}
	if first := s.Start.Add(s.Delay); now.Before(first) {
		return first, true
	}
	return now, true
}
