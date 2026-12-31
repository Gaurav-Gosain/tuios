package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestReviewCompareDropsOlderRows(t *testing.T) {
	m, f := reviewOS(t)
	f.fan = runningFan()
	openReviewed(t, m)
	first, _ := openCompare(t, m)
	m.ReviewCompareBack()
	f.fan = map[string]any{"group": "g", "rows": []map[string]any{
		{"session": "api-1"},
		{"session": "api-2", "verify": session.FanVerify{Command: "go test ./...", State: session.VerifyPassed}},
	}}
	second, _ := openCompare(t, m)
	c := m.review.compare
	if m.applyReviewCompare(first) != nil || !c.loading {
		t.Fatal("An old reply ended the new request.")
	}
	if m.applyReviewCompare(second) != nil || c.loading {
		t.Fatal("The current reply did not finish the request.")
	}
	if m.applyReviewCompare(first) != nil || c.rows[1].Verify.State != session.VerifyPassed || m.review.fan.Rows[1].Verify.State != session.VerifyPassed {
		t.Fatal("An old reply replaced the completed check.")
	}
	m.ReviewCompareBack()
	pending, _ := openCompare(t, m)
	retry := m.applyReviewVerify(ReviewVerifyMsg{Gen: m.review.gen, Command: "go test", Sessions: []string{"api-1"}})
	if m.applyReviewCompare(pending) != nil || retry == nil || !c.loading {
		t.Fatal("The new check lost the request for file counts.")
	}
	fresh, ok := retry().(ReviewCompareMsg)
	if !ok || !fresh.Changes || fresh.TickGen != c.tickGen {
		t.Fatal("Review did not request current file counts.")
	}
}
