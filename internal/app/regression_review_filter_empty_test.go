package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestReviewRefreshDistinguishesFilteredFilesFromCleanDiff(t *testing.T) {
	m, _ := reviewOS(t)
	m.Width, m.Height = 150, 30
	r := &m.review
	r.pending = true
	authors := []review.Author{{Kind: "agent", Agent: "codex"}, {Kind: "person"}}
	files := []review.File{
		{Path: "agent.go", Hunks: []review.Hunk{{Lines: []review.Line{{Op: review.OpAdd, Origin: 1}}}}},
		{Path: "mine.go", Hunks: []review.Hunk{{Lines: []review.Line{{Op: review.OpAdd, Origin: 2}}}}},
	}
	refresh := func(n int) []string {
		m.applyReviewDiff(ReviewDiffMsg{Gen: r.gen, Query: r.query, Diff: &reviewDiffResult{
			Base: "main", Authors: authors, Files: files[:n], Totals: review.Totals{Files: n},
		}})
		return reviewFrameText(t, m)
	}
	refresh(2)
	m.ReviewWhoMenu()
	m.ReviewWhoToggle()
	m.ReviewWhoMenu()
	if len(r.files) != 1 || r.files[0].path != "mine.go" {
		t.Fatal("The filter did not hide the agent.")
	}
	if got := refresh(1); rowWith(got, "The filter hides all files") < 0 || rowWith(got, "No changes against") >= 0 {
		t.Fatal("The review reports a clean diff when a changed file is hidden.")
	}
	if rowWith(refresh(0), "No changes against main") < 0 {
		t.Fatal("The review did not report a clean diff.")
	}
}
