package app

import "testing"

func TestReviewKeepsLatestIndex(t *testing.T) {
	m, _ := reviewOS(t)
	openReviewed(t, m)
	first := m.reviewIndexCmd()
	second := m.reviewIndexCmd()
	latest := second().(ReviewIndexMsg)
	m.applyReviewIndex(latest)
	if latest.Index == nil || m.review.index != latest.Index {
		t.Fatal("Review ignored the current index.")
	}
	m.applyReviewIndex(first().(ReviewIndexMsg))
	if m.review.index != latest.Index {
		t.Fatal("An earlier read replaced the current index.")
	}
}
