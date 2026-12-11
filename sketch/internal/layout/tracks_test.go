package layout

import (
	"math"
	"testing"
)

// TestPlainTracksStayLinear gives tracks to the pieces of one gap, too many to weigh, at two
// sizes sixteen times apart. Not part of pele. Trying every track against every piece on it took
// time quadratic in the pieces: stepped edges between two groups, 20,000 of them, took 3 s.
// The bound is on the ratio of the steps plainTracks counts at the two sizes: about 25 for
// plainTracks, 256 for a quadratic loop. Steps, not time: a ratio of times also grows with
// the load, as the large gap loses more of the caches to the tests beside it.
func TestPlainTracksStayLinear(t *testing.T) {
	shapes := map[string]func(n int) (from, to []float64){
		"crossing": func(n int) (from, to []float64) {
			for i := range n {
				from = append(from, float64(20*i))
				to = append(to, float64(20*((i*7919)%n)+10))
			}
			return from, to
		},
		"fan": func(n int) (from, to []float64) {
			for i := range n {
				from = append(from, 0)
				to = append(to, float64(20*(i/2+1)*(1-2*(i%2))))
			}
			return from, to
		},
		"fans": func(n int) (from, to []float64) {
			for i := range n {
				from = append(from, float64(160*(i/8)))
				to = append(to, float64(20*((i*7919)%n)+10))
			}
			return from, to
		},
	}
	steps := func(shape func(int) ([]float64, []float64), n int) int {
		from, to := shape(n)
		LO, HI := make([]float64, n), make([]float64, n)
		seq := make([]int, 0, n)
		for k := range n {
			LO[k], HI[k] = math.Min(from[k], to[k]), math.Max(from[k], to[k])
			if HI[k]-LO[k] >= IN_LINE {
				seq = append(seq, k)
			}
		}
		sortBy(seq, func(a, b int) float64 {
			return or(or(HI[b]-LO[b]-(HI[a]-LO[a]), LO[a]-LO[b]), float64(a-b))
		})
		_, ok, work := plainTracksWork(seq, from, to, LO, HI, make([]int, n))
		if !ok {
			t.Fatalf("plainTracks refused %d pieces, so the quadratic loop gives them tracks", n)
		}
		return work
	}
	for name, shape := range shapes {
		small, large := steps(shape, 1000), steps(shape, 16000)
		t.Logf("%s: %d steps for 1,000 pieces, %d for 16,000", name, small, large)
		if large > 80*small {
			t.Errorf("%s: 16,000 pieces took %d steps, %.0f times as many as 1,000, want at most 80", name, large, float64(large)/float64(small))
		}
	}
}
