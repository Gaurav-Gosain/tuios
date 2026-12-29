package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestReviewAsksBeforeRevertingMixedHunk(t *testing.T) {
	m, _ := reviewOS(t)
	r := &m.review
	r.open = true
	lines := []review.Line{
		{Op: review.OpAdd, Origin: 2, New: 10, Text: "first"},
		{Op: review.OpAdd, Origin: 2, New: 11, Text: "second"},
		{Op: review.OpContext, New: 12, Old: 10, Text: "unchanged"},
		{Op: review.OpAdd, Origin: 1, New: 13, Text: "mine"},
	}
	r.diff = &reviewDiffResult{Session: "here", Window: "w-1",
		Authors: []review.Author{{Kind: "person"}, {Kind: "agent", Agent: "codex", Pane: "w-1"}},
		Files:   []review.File{{Path: "b.go", Status: "M", Hunks: []review.Hunk{{Header: "@@ -10 +10,4 @@", Lines: lines}}}},
	}
	r.rebuildFiles()
	for _, cursor := range []int{0, 4} {
		r.cursor = cursor
		if m.ReviewRevert() != nil || !m.ReviewRevertAsking() || r.staging {
			t.Fatalf("Row %d did not ask before reverting my line.", cursor)
		}
		if m.ReviewRevertAnswer(false) != nil || m.ReviewRevertAsking() {
			t.Fatal("Cancel should keep the hunk.")
		}
	}
	for _, line := range []review.Line{
		{Op: review.OpAdd, New: 13, Text: "unknown"},
		{Op: review.OpAdd, Origin: 2, New: 13, Text: "uncertain", Unsure: true},
	} {
		lines[3] = line
		if m.ReviewRevert() != nil || !m.ReviewRevertAsking() || r.staging {
			t.Fatalf("The revert did not ask about the %s line.", line.Text)
		}
		m.ReviewRevertAnswer(false)
	}
	lines[3] = review.Line{Op: review.OpAdd, Origin: 2, New: 13, Text: "third"}
	if m.ReviewRevert() == nil || m.ReviewRevertAsking() {
		t.Fatal("Only the agent changed the hunk. A context line should not cause a prompt.")
	}
}
