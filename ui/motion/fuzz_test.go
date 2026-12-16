package motion

import (
	"math"
	"testing"
	"time"
)

// FuzzSpring steps any spring. The result is finite, one step equals two
// half steps, and a damped spring never gains energy.
func FuzzSpring(f *testing.F) {
	f.Add(380.0, 32.0, 1.0, 0.0, int64(16))
	f.Add(100.0, 60.0, -3.0, 40.0, int64(500))
	f.Add(400.0, 40.0, 0.5, -5.0, int64(1))
	f.Fuzz(func(t *testing.T, k, c, x0, v0 float64, msec int64) {
		if !(k > 0.1 && k < 1e5) || !(c >= 0 && c < 1e4) || !(math.Abs(x0) < 1e6) || !(math.Abs(v0) < 1e6) {
			return
		}
		dt := time.Duration(msec%5000) * time.Millisecond
		if dt <= 0 {
			return
		}
		x1, v1 := advance(x0, v0, k, c, dt.Seconds())
		if !finite(x1) || !finite(v1) {
			t.Fatalf("not finite: %v %v", x1, v1)
		}
		h := dt.Seconds() / 2
		xa, va := advance(x0, v0, k, c, h)
		x2, v2 := advance(xa, va, k, c, h)
		scale := 1 + math.Abs(x0) + math.Abs(v0)
		if math.Abs(x1-x2) > 1e-6*scale || math.Abs(v1-v2) > 1e-6*scale*math.Sqrt(k) {
			t.Fatalf("one step (%g, %g), two half steps (%g, %g)", x1, v1, x2, v2)
		}
		e0 := 0.5*v0*v0 + 0.5*k*x0*x0
		e1 := 0.5*v1*v1 + 0.5*k*x1*x1
		if e1 > e0*(1+1e-9)+1e-9 {
			t.Fatalf("energy grew from %g to %g", e0, e1)
		}
	})
}
