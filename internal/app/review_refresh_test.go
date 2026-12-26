package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func pagedReviewDiff(path string, rows int) *reviewDiffResult {
	return &reviewDiffResult{Files: []review.File{{
		Path: path, Paged: true, Hunks: []review.Hunk{{Header: "@@ changes @@", Rows: rows}},
	}}}
}

func TestReviewPagesAfterFileDisappears(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	m.review.pending = true
	m.applyReviewDiff(ReviewDiffMsg{Diff: pagedReviewDiff("first", 5000)})
	m.ReviewEdge(true)
	if m.review.cursor < 4000 {
		t.Fatal("the cursor did not reach the end of the first file")
	}
	m.applyReviewDiff(ReviewDiffMsg{Live: true, Diff: pagedReviewDiff("second", 500)})
	if m.reviewPageRead() == nil || m.review.pages[reviewPageKey{path: "second"}] != reviewPageAsked {
		t.Fatal("the review did not request the first page of the remaining file")
	}
}

func TestReviewIgnoresPageFromPreviousDiff(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	m.review.pending = true
	m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage(`{"page":{"lines":[{"op":"add","text":"previous"}]}}`), nil
	}
	m.applyReviewDiff(ReviewDiffMsg{Diff: pagedReviewDiff("same", 500)})
	cmd := m.reviewPageRead()
	if cmd == nil {
		t.Fatal("the review did not request a page")
	}
	m.applyReviewDiff(ReviewDiffMsg{Live: true, Diff: pagedReviewDiff("same", 500)})
	m.applyReviewPage(cmd().(ReviewPageMsg))
	next := m.reviewPageRead()
	if next == nil {
		t.Fatal("the old page stopped the review from requesting the new page")
	}
	if line := m.review.diff.Files[0].Hunks[0].Lines[0]; line.Text != "" {
		t.Fatalf("the old page replaced a line in the new diff with %q", line.Text)
	}
	current := next().(ReviewPageMsg)
	current.Lines[0].Text = "current"
	m.applyReviewPage(current)
	m.applyReviewPage(cmd().(ReviewPageMsg))
	if line := m.review.diff.Files[0].Hunks[0].Lines[0]; line.Text != "current" {
		t.Fatalf("the review kept %q instead of the current page", line.Text)
	}
}

func TestReviewPagesAfterManualReload(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	m.review.pending = true
	m.applyReviewDiff(ReviewDiffMsg{Diff: pagedReviewDiff("same", 5000)})
	m.ReviewEdge(true)
	m.applyReviewDiff(ReviewDiffMsg{Diff: pagedReviewDiff("same", 500)})
	if m.reviewPageRead() == nil || m.review.pages[reviewPageKey{path: "same", page: 1}] != reviewPageAsked {
		t.Fatal("the review did not request the last remaining page")
	}
}
