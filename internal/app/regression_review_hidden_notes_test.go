package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestReviewKeepsHiddenFileWithNotesOutOfList(t *testing.T) {
	m := &OS{Width: 140, Height: 40}
	r := &m.review
	r.open, r.listFocus = true, true
	file := func(path string, origin int) review.File {
		return review.File{Path: path, Hunks: []review.Hunk{{Lines: []review.Line{{Op: review.OpAdd, Origin: origin}}}}}
	}
	r.diff = &reviewDiffResult{
		Authors: []review.Author{{Kind: "agent", Agent: "codex"}, {Kind: "person"}},
		Files:   []review.File{file("hidden.go", 1), file("visible.go", 2)},
	}
	r.notes = []review.Note{{ID: "a", Path: "hidden.go"}, {ID: "b", Path: "gone.go"}}
	r.rebuildFiles()
	m.ReviewWhoMenu()
	m.ReviewWhoToggle()
	if len(r.files) != 2 || r.files[0].path != "visible.go" || r.files[1].path != "gone.go" || r.files[1].file != nil {
		t.Fatalf("The filter left the wrong files in the list. Got %v.", r.files)
	}
	m.ReviewWhoToggle()
	if len(r.files) != 3 || r.files[0].file != &r.diff.Files[0] || len(r.notesOn("hidden.go")) != 1 {
		t.Fatal("Showing the author again did not restore the file with its note.")
	}
}
