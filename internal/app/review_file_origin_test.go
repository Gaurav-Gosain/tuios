package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

// A file's origin is kept for the diff it came from. A new diff, even one
// that reuses the file's address, is read again.
func TestReviewFileOriginFollowsTheDiff(t *testing.T) {
	f := &review.File{Hunks: []review.Hunk{{Lines: []review.Line{{Op: review.OpAdd, Origin: 1}}}}}
	r := &reviewState{diff: &reviewDiffResult{}}
	if got := r.fileOrigin(f); got != 1 {
		t.Fatalf("origin %d, want 1", got)
	}
	f.Hunks[0].Lines[0].Origin = 2
	if got := r.fileOrigin(f); got != 1 {
		t.Fatalf("origin %d within one diff, want the kept 1", got)
	}
	r.diff = &reviewDiffResult{}
	if got := r.fileOrigin(f); got != 2 {
		t.Fatalf("origin %d after a new diff, want 2", got)
	}
}
