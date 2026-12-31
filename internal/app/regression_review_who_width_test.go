package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/charmbracelet/x/ansi"
)

func TestReviewWhoMenuShowsAndClicksTheSelectedAuthor(t *testing.T) {
	m, _ := reviewOS(t)
	m.Height = 24
	r := &m.review
	r.open, r.listFocus = true, true
	r.diff = &reviewDiffResult{Authors: []review.Author{
		{Kind: "agent", Agent: "claude-code"}, {Kind: "agent", Agent: "codex"}, {Kind: "person"},
	}}
	for i, path := range []string{"a.go", "b.go", "c.go"} {
		h := review.Hunk{Lines: []review.Line{{Op: review.OpAdd, Origin: i + 1}}}
		r.diff.Files = append(r.diff.Files, review.File{Path: path, Hunks: []review.Hunk{h}})
	}
	r.rebuildFiles()
	m.ReviewWhoMenu()
	for width := reviewMinW; width <= 150; width++ {
		m.Width, r.filter.at = width, 0
		for i, label := range []string{"claude-code 1", "codex 1", "you 1", "everyone"} {
			if i > 0 {
				m.ReviewWhoMove(1)
			}
			line := ansi.Strip(m.reviewWhoMenuLine(m.Width-2, m.reviewLook().pal))
			before, _, found := strings.Cut(line, label)
			if !found || ansi.StringWidth(line) != width-2 {
				t.Fatalf("Check %q at width %d in %q.", label, width, line)
			}
			for _, span := range r.filter.items {
				if span.x0 > span.x1 || span.x1 > r.hintHits[0].x0 {
					t.Fatalf("An item overlaps a key hint at width %d.", width)
				}
			}
			x := 1 + ansi.StringWidth(before)
			if x < r.filter.items[i].x0 || x+ansi.StringWidth(label) > r.filter.items[i].x1 {
				t.Fatalf("The click area misses %q at width %d.", label, width)
			}
			if i < 2 {
				continue
			}
			if !m.reviewWhoClick(x, r.hintRow) || r.filter.at != i || r.filter.hidden["you"] != (i == 2) {
				t.Fatalf("The click on %q selected the wrong item.", label)
			}
		}
	}
}
