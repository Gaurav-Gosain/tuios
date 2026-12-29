package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestReviewAttemptDropsQueuedStage(t *testing.T) {
	m := &OS{}
	r := &m.review
	r.open, r.staging = true, true
	r.query = reviewQuery{Session: "first"}
	r.diff = &reviewDiffResult{Session: "first"}
	r.compare = &reviewCompare{shown: true, from: r.query}
	ran := false
	m.queueReviewStage(func() tea.Cmd { ran = true; return nil })
	m.reviewFromCompare(reviewQuery{Session: "second"}, "second")
	r.staging = false
	m.nextQueuedReviewStage()
	if ran {
		t.Fatal("A queued stage ran after the attempt changed.")
	}
	m.queueReviewStage(func() tea.Cmd { ran = true; return nil })
	m.nextQueuedReviewStage()
	if !ran {
		t.Fatal("The new attempt lost its queue.")
	}
}
