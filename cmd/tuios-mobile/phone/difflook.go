package phone

import (
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/editor"

	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	diffTint = 0.13
	diffMark = 0.24
)

// diffTone is how the lines of a change look: the ground of the line, the ground
// of the words that changed in it, and its sign.
func diffTone(op string) (tint, mark s.Color, sign string, ink s.Color) {
	switch op {
	case review.OpAdd:
		return tone.Ok.Alpha(diffTint), tone.Ok.Alpha(diffMark), "+", tone.Ok
	case review.OpDelete:
		return tone.Err.Alpha(diffTint), tone.Err.Alpha(diffMark), "-", tone.Err
	}
	return s.Transparent, s.Transparent, " ", tone.Text3
}

// diffFace draws a line of a change in every place that shows one: its numbers,
// its sign and its code. one leaves out the number of the old side.
type diffFace struct {
	line   review.Line
	spans  []ui.Span
	digits int
	edge   s.Color
	one    func() bool
	flat   bool
}

func (x diffFace) style() s.Attr {
	tint, _, _, _ := diffTone(x.line.Op)
	return s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Background(tint))
}

func (x diffFace) draw() {
	l := x.line
	_, _, sign, ink := diffTone(l.Op)
	scale := textScale()
	wide := func() s.Length { return s.Px((float32(x.digits)*6.8 + 8) * scale()) }
	number := func(n int) {
		words := ""
		if n > 0 {
			words = itoa(n)
		}
		mono(words, fontGutter, tone.Text3).Style(s.Width(wide), s.NoShrink(true), s.TextAlign(s.End)).Unselectable()
	}
	ui.Row().Style(s.NoShrink(true), s.Align(s.Start), s.Padding(1, 6, 1, 4), s.Background(x.edge)).Children(func() {
		ui.Show(x.one, func() {
			_, n := lineSide(l)
			number(n)
		}, func() {
			number(l.Old)
			number(l.New)
		})
	})
	mono(sign, fontCode, ink).Style(s.NoShrink(true), s.MinWidth(16), s.PaddingY(1), s.TextAlign(s.Center)).Unselectable()
	code := ui.Spans(x.spans).Style(monoFace(fontCode), s.TextColor(tone.Text), s.Padding(1, 14, 1, 0))
	if x.flat {
		code.Style(s.NoWrap(true))
		return
	}
	code.Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
}

// row is the line alone, to read and to choose text in.
func (x diffFace) row() {
	words := x.line.Text
	switch x.line.Op {
	case review.OpAdd:
		words = "Added: " + words
	case review.OpDelete:
		words = "Removed: " + words
	}
	readsAs(ui.Row().Style(x.style()), words).Children(x.draw)
}

func hunkDigits(hunks []review.Hunk) int {
	n := 1
	for _, h := range hunks {
		n = max(n, len(itoa(max(h.OldStart+h.OldLines, h.NewStart+h.NewLines))))
	}
	return n
}

// changedWords are the parts of each line that changed against the line it
// stands for.
func changedWords(lines []review.Line) [][]diffview.Range {
	kinds, out := make([]diffview.Kind, len(lines)), make([][]diffview.Range, len(lines))
	for i, l := range lines {
		switch l.Op {
		case review.OpAdd:
			kinds[i] = diffview.Add
		case review.OpDelete:
			kinds[i] = diffview.Delete
		default:
			kinds[i] = diffview.Context
		}
	}
	for _, p := range diffview.Pairs(kinds) {
		if p.Left >= 0 && p.Right >= 0 && p.Left != p.Right {
			out[p.Left], out[p.Right] = diffview.Words(lines[p.Left].Text, lines[p.Right].Text)
		}
	}
	return out
}

// patchFile is the change of one file as git prints it.
func patchFile(patch string) *review.File {
	list, err := editor.ParsePatch(patch)
	if err != nil || len(list) == 0 || len(list[0].Hunks) == 0 {
		return nil
	}
	f := &review.File{Path: list[0].NewName}
	if f.Path == "" {
		f.Path = list[0].OldName
	}
	for _, h := range list[0].Hunks {
		out := review.Hunk{Header: "@@ @@ " + h.Section, OldStart: h.OldStart, OldLines: h.OldLines, NewStart: h.NewStart, NewLines: h.NewLines}
		was, is := h.OldStart, h.NewStart
		for _, l := range h.Lines {
			if l == "" || l[0] == '\\' {
				continue
			}
			x := review.Line{Text: strings.TrimSuffix(l[1:], "\r")}
			switch l[0] {
			case '+':
				x.Op, x.New = review.OpAdd, is
				is++
			case '-':
				x.Op, x.Old = review.OpDelete, was
				was++
			default:
				x.Op, x.Old, x.New = review.OpContext, was, is
				was++
				is++
			}
			out.Lines = append(out.Lines, x)
		}
		f.Hunks = append(f.Hunks, out)
	}
	return f
}

// changesFace is the change of a file, over the whole width of its page. side is
// the room that the page keeps at its edges.
func (a *App) changesFace(patch string, side float32) {
	f := patchFile(patch)
	if f == nil {
		noFace("git says that the file changed, and shows no lines of it.")
		return
	}
	type at struct{ h, l int }
	var rows []at
	for h := range f.Hunks {
		rows = append(rows, at{h, -1})
		for l := range f.Hunks[h].Lines {
			rows = append(rows, at{h, l})
		}
	}
	spans, digits := inkFile(f), hunkDigits(f.Hunks)
	in := column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.MarginX(-side)).Selectable()
	width := in.Size()
	narrow := func() bool { return width.Get().Width < reviewWide*0.6 }
	in.Children(func() {
		ui.List(rows, func(x at) at { return x }, func(x at, _ ui.ListRow) {
			if x.l < 0 {
				hunkRow(&f.Hunks[x.h])
				return
			}
			diffFace{line: f.Hunks[x.h].Lines[x.l], spans: spans[x.h][x.l], digits: digits, one: narrow}.row()
		}).EstimatedRowHeight(fontCode.Line+2).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
	})
}

// stepHunks are the parts of a change that an agent made.
func stepHunks(d *transcriptview.Diff) []review.Hunk {
	out := make([]review.Hunk, len(d.Hunks))
	for i, h := range d.Hunks {
		was, is := h.OldStart, h.NewStart
		lines := make([]review.Line, len(h.Lines))
		for j := range h.Lines {
			l := &h.Lines[j]
			x := review.Line{Op: review.OpContext, Text: l.Text}
			switch l.Op {
			case "+":
				x.Op, x.New = review.OpAdd, is
				is++
			case "-":
				x.Op, x.Old = review.OpDelete, was
				was++
			default:
				x.Old, x.New = was, is
				was++
				is++
			}
			lines[j] = x
		}
		out[i] = review.Hunk{OldStart: h.OldStart, OldLines: was - h.OldStart, NewStart: h.NewStart, NewLines: is - h.NewStart, Lines: lines}
	}
	return out
}

// diffLines shows the lines of a change, at most most of them, and returns how
// many it shows. Each line stays on one row.
func diffLines(d *transcriptview.Diff, most int) int { return stepLines(d, most, false) }

// diffWhole shows all lines of a change as the page of changes does.
func diffWhole(d *transcriptview.Diff) { stepLines(d, 1<<30, true) }

func stepLines(d *transcriptview.Diff, most int, whole bool) int {
	shown, hunks := 0, stepHunks(d)
	digits := hunkDigits(hunks)
	for i := range hunks {
		switch {
		case shown >= most:
			return shown
		case whole:
			hunkRow(&hunks[i])
		case i > 0:
			ui.Box().Style(s.Height(10))
		}
		for j, l := range hunks[i].Lines {
			if shown >= most {
				return shown
			}
			shown++
			_, mark, _, _ := diffTone(l.Op)
			diffFace{line: l, spans: lineSpans(&d.Hunks[i].Lines[j], mark), digits: digits, one: always, flat: !whole}.row()
		}
	}
	if d.Truncated {
		txt("The rest of this change is in the terminal.", font.Small, tone.Text3).Style(s.Padding(8, 16, 0, 16))
	}
	return shown
}

func always() bool { return true }

func wordAt(marks []diffview.Range, at int) (in bool, end int) {
	i := slices.IndexFunc(marks, func(r diffview.Range) bool { return at < r.End })
	if i < 0 {
		return false, 1 << 30
	}
	if at < marks[i].Start {
		return false, marks[i].Start
	}
	return true, marks[i].End
}
