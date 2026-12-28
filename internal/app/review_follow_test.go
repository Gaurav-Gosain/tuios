package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestReviewNextNewOnEmptyDiff(t *testing.T) {
	m := &OS{}
	m.review.follow.fresh = map[string]bool{"gone": true}
	if m.ReviewNextNew() {
		t.Fatal("the empty review selected a hunk")
	}
}

// TestReviewFreshCountCountsShownHunks counts a new hunk that the ] key can
// reach, and neither one that is gone nor one of an author who is hidden.
func TestReviewFreshCountCountsShownHunks(t *testing.T) {
	m := &OS{}
	r := &m.review
	h := func(text string, origin int) review.Hunk {
		return review.Hunk{NewStart: 1, NewLines: 1, Lines: []review.Line{{Op: review.OpAdd, New: 1, Text: text, Origin: origin}}}
	}
	mine, theirs := h("mine", 1), h("theirs", 2)
	r.diff = &reviewDiffResult{Files: []review.File{{Path: "a.go", Hunks: []review.Hunk{mine, theirs}}}}
	r.diff.Authors = []review.Author{{Kind: "you"}, {Kind: "agent", Agent: "codex"}}
	r.rebuildFiles()
	r.follow.fresh = map[string]bool{reviewHunkKey("a.go", mine): true, reviewHunkKey("a.go", theirs): true, "gone": true}
	if got := r.reviewFreshCount(); got != 2 {
		t.Errorf("%d new hunks, want 2: one of the three is gone", got)
	}
	r.filter.hidden = map[string]bool{"codex": true}
	if got := r.reviewFreshCount(); got != 1 {
		t.Errorf("%d new hunks with codex hidden, want 1", got)
	}
}
