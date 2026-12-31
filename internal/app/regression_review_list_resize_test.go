package app

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestReviewShorterListKeepsLastFileVisible(t *testing.T) {
	m, _ := reviewOS(t)
	m.Width, m.Height = 120, 22
	r := &m.review
	r.open, r.listFocus = true, true
	r.diff = &reviewDiffResult{Totals: review.Totals{Files: 12}}
	for i := range 12 {
		r.diff.Files = append(r.diff.Files, review.File{Path: fmt.Sprintf("p%02d.go", i), Status: "M"})
	}
	r.rebuildFiles()
	m.ReviewEdge(true)
	reviewFrameText(t, m)
	if r.file != 11 || r.listScroll != 0 {
		t.Fatal("The last file should fit in the original list.")
	}
	m.Height = 12
	lines := reviewFrameText(t, m)
	if r.listScroll != 6 || rowWith(lines, "p11.go") < 0 {
		t.Fatalf("The last file disappeared. The list starts at index %d.", r.listScroll)
	}
	m.ReviewMouseWheel(3, reviewPaneTop, -2)
	reviewFrameText(t, m)
	if r.listScroll != 4 || r.file != 11 {
		t.Fatal("Drawing the same height should keep the wheel position.")
	}
}
