package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestReviewOpenEditorWaitsForSelectedLine(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	m.review.pending = true
	d := pagedReviewDiff("data.txt", 6000)
	d.Worktree = "/work"
	d.Files[0].Hunks[0].NewStart = 1
	m.applyReviewDiff(ReviewDiffMsg{Diff: d})
	m.ReviewEdge(true)
	row, ok := m.reviewRowUnderCursor()
	if !ok || row.kind != reviewRowLine || row.line != 5999 {
		t.Fatal("The cursor did not reach the last line.")
	}
	if m.ReviewOpenEditor() != nil || !m.ReviewOpen() {
		t.Fatal("Review opened the editor before the selected line arrived.")
	}
	h := &d.Files[0].Hunks[0]
	h.Lines[row.line] = review.Line{Op: "add", New: 6000, Text: "last"}
	if reviewOpenLine(*h, row) != 6000 || m.ReviewOpenEditor() == nil || m.ReviewOpen() {
		t.Fatal("Review did not open the editor at the loaded line.")
	}
}
