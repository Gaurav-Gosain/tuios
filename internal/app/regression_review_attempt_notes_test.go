package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestReviewNotesStayWithTheirAttempt(t *testing.T) {
	for _, action := range []string{"remove", "send"} {
		t.Run(action, func(t *testing.T) {
			m, f := reviewOS(t)
			f.fan = runningFan()
			f.notes = []review.Note{
				{ID: "n1", Path: "api/retry.go", Side: "new", Line: 42, Text: "resolve this", By: "human"},
				{ID: "n2", Path: "api/retry.go", Side: "new", Line: 44, Text: "first attempt", By: "human"},
			}
			openReviewed(t, m)
			var deliver func()
			if action == "remove" {
				for i, row := range m.reviewRows(m.reviewRowsWidth()) {
					if row.kind == reviewRowNote && row.note == 0 {
						m.review.cursor = i
						break
					}
				}
				reply := m.ReviewResolveNote()().(ReviewNotesMsg)
				deliver = func() { m.applyReviewNotes(reply) }
			} else {
				reply := m.ReviewSend()().(ReviewSentMsg)
				deliver = func() { m.applyReviewSent(reply) }
			}
			comparison, _ := openCompare(t, m)
			m.applyReviewCompare(comparison)
			m.ReviewCompareMove(-1)
			f.diff["session"], f.diff["window"] = "api-1", "w-2"
			f.notes = []review.Note{{ID: "n3", Path: "api/retry.go", Side: "new", Line: 42, Text: "second attempt", By: "human"}}
			next := m.ReviewCompareOpen()().(ReviewDiffMsg)
			if action == "send" {
				deliver()
			}
			m.applyReviewDiff(next)
			if action == "remove" {
				deliver()
			}
			if m.review.query.Session != "api-1" || len(m.review.notes) != 1 || m.review.notes[0].ID != "n3" {
				t.Fatalf("The new attempt has the wrong notes. Got %v.", m.review.notes)
			}
			m.applyReviewSent(m.ReviewSend()().(ReviewSentMsg))
			if m.review.notes[0].SentAt == 0 {
				t.Fatal("Review did not mark the current note as sent.")
			}
		})
	}
}
