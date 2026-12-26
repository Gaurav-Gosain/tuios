package app

import "testing"

func TestReviewNextNewOnEmptyDiff(t *testing.T) {
	m := &OS{}
	m.review.follow.fresh = map[string]bool{"gone": true}
	if m.ReviewNextNew() {
		t.Fatal("the empty review selected a hunk")
	}
}
