package app

import (
	"errors"
	"testing"
)

func TestReviewRetriesFailedPageAfterMoving(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	m.review.pending = true
	d := pagedReviewDiff("large", 6000)
	m.applyReviewDiff(ReviewDiffMsg{Diff: d})
	if m.reviewPageRead() == nil {
		t.Fatal("Expected a page request.")
	}
	m.reviewPageRead()
	m.applyReviewPage(ReviewPageMsg{diff: d, Path: "large", Header: d.Files[0].Hunks[0].Header, Err: errors.New("timeout")})
	if m.reviewPageRead() != nil {
		t.Error("The idle view repeated the request.")
	}
	m.ReviewMove(1)
	if m.reviewPageRead() == nil {
		t.Fatal("The cursor moved but Review did not retry.")
	}
}
