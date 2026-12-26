package app

import (
	"image/color"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

type reviewAuthorInfo = review.Author

func (r *reviewState) reviewAuthorOf(origin int) (reviewAuthorInfo, bool) {
	if r.diff == nil || origin < 1 || origin > len(r.diff.Authors) {
		return reviewAuthorInfo{}, false
	}
	return r.diff.Authors[origin-1], true
}

func (r *reviewState) reviewAuthorInk(origin int, pal *chromekit.Palette) color.Color {
	a, ok := r.reviewAuthorOf(origin)
	if !ok || a.Kind != "agent" {
		return pal.Warning
	}
	var names []string
	for _, b := range r.diff.Authors {
		if b.Kind == "agent" && !slices.Contains(names, b.Agent) {
			names = append(names, b.Agent)
		}
	}
	inks := []color.Color{pal.AccentBright, pal.Info, pal.Busy, pal.Attention}
	return inks[slices.Index(names, a.Agent)%len(inks)]
}

func reviewAuthorBar() string {
	if chromekit.UseASCII() {
		return "|"
	}
	return "▎"
}

func reviewMainOrigin(lines []review.Line) (main, second int) {
	return review.MainOrigin(lines)
}

func reviewFileOrigin(f *review.File) int {
	if f == nil {
		return 0
	}
	main, _ := review.FileMainOrigin(f.Hunks)
	return main
}

func (r *reviewState) fileOrigin(f *review.File) int {
	if f == nil {
		return 0
	}
	if r.origins == nil || r.originsOf != r.diff {
		r.origins, r.originsOf = map[*review.File]int{}, r.diff
	}
	o, ok := r.origins[f]
	if !ok {
		o = reviewFileOrigin(f)
		r.origins[f] = o
	}
	return o
}

func (r *reviewState) reviewAuthorWords(origin int, now time.Time, unsure bool) (name, rest string) {
	var authors []review.Author
	if r.diff != nil {
		authors = r.diff.Authors
	}
	name, rest = review.AuthorWords(authors, origin, unsure)
	a, ok := r.reviewAuthorOf(origin)
	if !ok || a.Kind != "agent" {
		return name, rest
	}
	switch {
	case a.Working:
		rest += " · writing"
	case a.At > 0:
		rest += " · " + units.Waited(a.At, now) + " ago"
	}
	return reviewText(name), rest
}

const reviewUnsureHint = "Not in the agent edits. The agent may have run a tool on it, or you changed it."

func reviewHunkUnsure(h review.Hunk, origin int) bool {
	return review.HunkUnsure(h, origin)
}

func (m *OS) reviewUnsureUnderCursor() bool {
	row, ok := m.reviewRowUnderCursor()
	e := m.review.currentFile()
	if !ok || e == nil || e.file == nil || row.hunk < 0 || row.hunk >= len(e.file.Hunks) {
		return false
	}
	h := e.file.Hunks[row.hunk]
	if row.kind == reviewRowLine && row.line >= 0 && row.line < len(h.Lines) {
		if l := h.Lines[row.line]; l.Op != "context" {
			return l.Unsure
		}
	}
	main, _ := reviewMainOrigin(h.Lines)
	return reviewHunkUnsure(h, main)
}

func (r *reviewState) reviewHunkChip(h review.Hunk, pal *chromekit.Palette, bg color.Color, now time.Time) []reviewSeg {
	main, second := reviewMainOrigin(h.Lines)
	if main == 0 {
		return nil
	}
	name, rest := r.reviewAuthorWords(main, now, reviewHunkUnsure(h, main))
	segs := []reviewSeg{{chromekit.Readable(r.reviewAuthorInk(main, pal), bg), name, true}, {chromekit.Readable(pal.FgDim, bg), rest, false}}
	if second != 0 {
		n2, _ := r.reviewAuthorWords(second, now, false)
		segs = append(segs, reviewSeg{chromekit.Readable(pal.FgDim, bg), " + ", false}, reviewSeg{chromekit.Readable(r.reviewAuthorInk(second, pal), bg), n2, true})
	}
	return segs
}
