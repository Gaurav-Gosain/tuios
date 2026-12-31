// Package voiceui draws a live dictation from samples and transcript snapshots.
package voiceui

import "math"

type sample struct{ Power, Pitch float32 }

// Meter keeps two seconds of levels. It never retains PCM.
type Meter struct {
	History [100]sample
	Seconds float32
}

// Feed takes a 20 ms block of mono 16 kHz audio.
func (m *Meter) Feed(pcm []float32) {
	if len(pcm) == 0 {
		return
	}
	var sum float64
	for _, v := range pcm {
		sum += float64(v * v)
	}
	power := float32(min(1, math.Log1p(55*math.Sqrt(sum/float64(len(pcm))))/2.55))
	last := m.History[0]
	pitch := last.Pitch
	if power > .09 {
		best := float32(.53)
		for k := 40; k <= min(len(pcm)/2, 200); k += 2 {
			var a, b float32
			for i := k; i < len(pcm); i += 2 {
				x, y := pcm[i], pcm[i-k]
				a += 2 * x * y
				b += x*x + y*y
			}
			if b > 0 && a/b > best {
				best = a/b + .025
				pitch = min(1, max(0, (16000/float32(k)-85)/260))
			}
		}
	}
	copy(m.History[1:], m.History[:])
	m.History[0] = sample{last.Power*.55 + power*.45, last.Pitch*.76 + pitch*.24}
	m.Seconds += float32(len(pcm)) / 16000
}
