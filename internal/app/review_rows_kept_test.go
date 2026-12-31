package app

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func randomReviewLines(rng *rand.Rand, n int) []review.Line {
	ops := []string{"", review.OpContext, review.OpAdd, review.OpAdd, review.OpDelete, review.OpDelete}
	lines := make([]review.Line, n)
	op := review.OpContext
	for i := range lines {
		if rng.IntN(4) == 0 {
			op = ops[rng.IntN(len(ops))]
		}
		if op == "" {
			continue
		}
		lines[i] = review.Line{Op: op, Old: i + 1, New: i + 1, Text: fmt.Sprintf("\tif v%d := f(%d); v%d > %d {", i%7, rng.IntN(9), i%7, rng.IntN(9))}
		if op != review.OpContext {
			lines[i].Origin = rng.IntN(3)
		}
	}
	return lines
}

func randomReviewDiff(rng *rand.Rand) *reviewDiffResult {
	d := &reviewDiffResult{Session: "s", Authors: []review.Author{{Agent: "one"}, {Agent: "two"}}}
	for i := range 3 {
		f := review.File{Path: fmt.Sprintf("f%d.go", i), Status: "M"}
		for h := range rng.IntN(5) {
			n := 1 + rng.IntN(30)
			f.Hunks = append(f.Hunks, review.Hunk{Header: fmt.Sprintf("@@ -%d +%d @@", h, h), OldStart: h * 40, NewStart: h * 40, OldLines: n, NewLines: n, Rows: n, Lines: randomReviewLines(rng, n)})
		}
		switch rng.IntN(8) {
		case 0:
			f.Skipped = true
		case 1:
			f.Binary = true
		case 2:
			f.Truncated = true
		}
		d.Files = append(d.Files, f)
	}
	return d
}

// TestReviewRowsKeptAreTheRowsBuilt compares the rows the review keeps with
// rows built from nothing, after each of many random changes to what the rows
// come from.
func TestReviewRowsKeptAreTheRowsBuilt(t *testing.T) {
	kept := 0
	for seed := range uint64(200) {
		rng := rand.New(rand.NewPCG(seed, 1))
		m := shotOS(t)
		m.Width, m.Height = 160, 40
		r := &m.review
		*r = reviewState{open: true, diff: randomReviewDiff(rng)}
		r.rebuildFiles()
		for step := range 150 {
			switch e := r.currentFile(); rng.IntN(10) {
			case 0:
				r.diff = randomReviewDiff(rng)
				r.hunks = nil
				r.rebuildFiles()
			case 1, 2:
				r.file = rng.IntN(max(len(r.files), 1))
			case 3, 4:
				if e != nil && e.file != nil && len(e.file.Hunks) > 0 {
					m.reviewToggleFold(rng.IntN(len(e.file.Hunks)))
				}
			case 5:
				r.filter.hidden = nil
				if rng.IntN(2) == 0 {
					r.filter.hidden = map[string]bool{r.reviewWho(1 + rng.IntN(2)): true}
				}
			case 6:
				r.notes = nil
				if e != nil && rng.IntN(2) == 0 {
					r.notes = []review.Note{{ID: "n", Path: e.path, Side: review.SideNew, Line: 1 + rng.IntN(60), Text: "look here"}}
				}
			case 7:
				r.editor = nil
				if e != nil && rng.IntN(2) == 0 {
					r.editor = &reviewEditor{kind: reviewEditNote, path: e.path, hunkIdx: 0, lineIdx: 0}
				}
			case 8:
				r.undo = nil
				if e != nil && rng.IntN(2) == 0 {
					r.undo = []reviewUndoStep{{revert: &reviewRevertStep{path: e.path, line: rng.IntN(120), lines: 1}}}
				}
			case 9:
				r.split = !r.split
			}
			before := r.plainRows
			got := slices.Clone(m.reviewRows(120))
			if len(before) > 0 && len(got) > 0 && len(r.plainRows) > 0 && &before[0] == &r.plainRows[0] && slices.Equal(got, before) {
				kept++
			}
			shape, rows := r.plainShape, r.plainRows
			r.plainShape, r.plainRows = nil, nil
			want := m.reviewRows(120)
			if !slices.Equal(got, want) {
				t.Fatalf("seed %d step %d: %d rows kept, %d built", seed, step, len(got), len(want))
			}
			r.plainShape, r.plainRows = shape, rows
		}
	}
	if kept < 1000 {
		t.Errorf("the kept rows answered %d reads, want at least 1000", kept)
	}
}

// TestReviewPageLooksLikeAWholeRead loads pages of a paged file in a random
// order, draws some lines between them, and compares the look of every line
// with the look of the same lines read at once.
func TestReviewPageLooksLikeAWholeRead(t *testing.T) {
	const n = 3*reviewPageSize + 77
	for seed := range uint64(40) {
		rng := rand.New(rand.NewPCG(seed, 2))
		m := shotOS(t)
		m.Width, m.Height = 160, 40
		r := &m.review
		hunk := review.Hunk{Header: "@@ -1 +1 @@", Rows: n}
		*r = reviewState{open: true, pages: map[reviewPageKey]uint8{}, diff: &reviewDiffResult{Session: "s", Files: []review.File{{Path: "a.go", Status: "M", Paged: true, Hunks: []review.Hunk{hunk}}}}}
		r.rebuildFiles()
		f := &r.diff.Files[0]
		r.reviewPagedLines(f)
		for step := range 12 {
			for range rng.IntN(8) {
				r.reviewHunk(f, 0, rng.IntN(n))
			}
			from := rng.IntN(n)
			lines := randomReviewLines(rng, min(1+rng.IntN(reviewPageSize), n-from))
			if rng.IntN(2) == 0 {
				lines[rng.IntN(len(lines))] = review.Line{Op: review.OpAdd, Text: strings.Repeat("x := 1; ", 4000)}
			}
			if rng.IntN(3) == 0 {
				for i := range lines {
					lines[i].Op = review.OpAdd
				}
			}
			m.applyReviewPage(ReviewPageMsg{diff: r.diff, Path: f.Path, Header: hunk.Header, From: from, Lines: lines})
			got := r.reviewHunk(f, 0, -1)
			fresh := (&reviewState{}).reviewHunk(f, 0, -1)
			if !slices.Equal(got.text, fresh.text) || !slices.Equal(got.kinds, fresh.kinds) {
				t.Fatalf("seed %d step %d: the lines differ from a whole read", seed, step)
			}
			if step%3 != 2 {
				continue
			}
			whole := &reviewState{}
			for l := range n {
				got, want := r.reviewHunk(f, 0, l), whole.reviewHunk(f, 0, l)
				if !reflect.DeepEqual(got.changed[l], want.changed[l]) || !reflect.DeepEqual(got.spans[l], want.spans[l]) {
					t.Fatalf("seed %d step %d line %d: changed %v and spans %v, want %v and %v", seed, step, l, got.changed[l], got.spans[l], want.changed[l], want.spans[l])
				}
			}
		}
	}
}

// TestAReviewKeyDoesNotCopyTheFile guards the cost of a key and of a page in a
// long paged file: neither makes memory that grows with the file.
func TestAReviewKeyDoesNotCopyTheFile(t *testing.T) {
	const n = 400_000
	m := shotOS(t)
	m.Width, m.Height = 160, 40
	r := &m.review
	*r = reviewState{open: true, pages: map[reviewPageKey]uint8{}, diff: &reviewDiffResult{Session: "s", Files: []review.File{{Path: "a.csv", Status: "M", Paged: true, Hunks: []review.Hunk{{Header: "@@ -0,0 +1 @@", Rows: n}}}}}}
	r.rebuildFiles()
	page := ReviewPageMsg{diff: r.diff, Path: "a.csv", Header: "@@ -0,0 +1 @@", Lines: randomReviewLines(rand.New(rand.NewPCG(1, 1)), reviewPageSize)}
	m.applyReviewPage(page)
	m.renderReview()
	res := testing.Benchmark(func(b *testing.B) {
		for b.Loop() {
			m.ReviewMove(1)
			m.applyReviewPage(page)
			m.renderReview()
		}
	})
	if got := res.AllocedBytesPerOp(); got > 4<<20 {
		t.Errorf("a key, a page and a frame made %d bytes in a file of %d lines, want at most 4 MB", got, n)
	}
}
