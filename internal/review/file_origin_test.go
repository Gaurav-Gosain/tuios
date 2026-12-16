package review

import (
	"math/rand/v2"
	"testing"
)

// FileMainOrigin over a file's hunks gives what MainOrigin gives over the
// file's lines joined in order.
func TestFileMainOriginMatchesJoinedLines(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	ops := []string{OpAdd, OpDelete, "context"}
	for range 2000 {
		hunks := make([]Hunk, rng.IntN(4))
		var all []Line
		for i := range hunks {
			for range rng.IntN(6) {
				l := Line{Op: ops[rng.IntN(len(ops))], Origin: rng.IntN(4)}
				hunks[i].Lines = append(hunks[i].Lines, l)
				all = append(all, l)
			}
		}
		m1, s1 := FileMainOrigin(hunks)
		m2, s2 := MainOrigin(all)
		if m1 != m2 || s1 != s2 {
			t.Fatalf("FileMainOrigin gave %d, %d and the joined lines %d, %d for %+v", m1, s1, m2, s2, hunks)
		}
	}
}
