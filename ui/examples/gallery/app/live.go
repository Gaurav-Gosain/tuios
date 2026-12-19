package app

import (
	"math"
	"time"
)

func wave(seed, t float64) float64 {
	v := 0.5 +
		0.22*math.Sin(t*0.31+seed*1.7) +
		0.14*math.Sin(t*0.73+seed*3.1) +
		0.09*math.Sin(t*1.9+seed*5.3) +
		0.05*math.Sin(t*4.7+seed*0.9)
	return min(max(v, 0), 1)
}

func push(values []float64, v float64) {
	copy(values, values[1:])
	values[len(values)-1] = v
}

type ticker struct {
	every time.Duration
	epoch time.Time
	n     int64
}

func (t *ticker) advance(now time.Time, most int) int {
	if t.epoch.IsZero() {
		t.epoch = now
	}
	n := int64(now.Sub(t.epoch) / t.every)
	d := n - t.n
	t.n = n
	if d < 0 {
		return 0
	}
	return int(min(d, int64(most)))
}

func (t *ticker) next(now time.Time) time.Time {
	return t.epoch.Add(time.Duration(t.n+1) * t.every)
}
