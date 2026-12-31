package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestReviewFoldLoadsNewlyVisibleHunk(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	r := &m.review
	r.pending = true
	d := pagedReviewDiff("data.txt", 5100)
	d.Files[0].Hunks = append(d.Files[0].Hunks, review.Hunk{Header: "@@ next @@", Rows: 10})
	m.applyReviewDiff(ReviewDiffMsg{Diff: d})
	r.pageRows = 30
	r.pages = map[reviewPageKey]uint8{{path: "data.txt"}: reviewPageLoaded}
	if m.reviewPageRead() != nil {
		t.Fatal("Review requested the loaded page.")
	}
	if !m.ReviewFoldHunk() || r.cursor != 0 {
		t.Fatal("The cursor did not stay on the first header.")
	}
	if m.reviewPageRead() == nil || r.pages[reviewPageKey{path: "data.txt", hunk: 1}] != reviewPageAsked {
		t.Fatal("Review did not request the second hunk after the fold.")
	}
	if m.reviewPageRead() != nil {
		t.Fatal("Review requested the same page twice.")
	}
}
