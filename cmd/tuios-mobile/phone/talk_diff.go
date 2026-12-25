package phone

import (
	"slices"
	"strings"
	"unicode/utf16"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown"
	"github.com/Gaurav-Gosain/mygo/v2/ui/syntax"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

var codeColors = markdown.DefaultCodeColors()

// codeColor is the color of a class of code, by the short name that the machine
// sends. The answer of an agent has the same colors.
func codeColor(class string) s.Color {
	kind := syntax.TokenText
	switch {
	case class == "":
	case class == "kt", class == "nc", class == "nb", class == "bp":
		kind = syntax.TokenType
	case class == "kc", class == "no":
		kind = syntax.TokenConstant
	case class[0] == 'k', class == "ow":
		kind = syntax.TokenKeyword
	case class == "nf", class == "fm":
		kind = syntax.TokenFunction
	case class == "nt":
		kind = syntax.TokenTag
	case class == "na":
		kind = syntax.TokenAttribute
	case class == "nd", class == "cp":
		kind = syntax.TokenMeta
	case class == "se":
		kind = syntax.TokenEscape
	case class[0] == 's':
		kind = syntax.TokenString
	case class[0] == 'm':
		kind = syntax.TokenNumber
	case class[0] == 'c':
		kind = syntax.TokenComment
	case class == "o":
		kind = syntax.TokenOperator
	}
	if kind == syntax.TokenText {
		return tone.Text
	}
	return codeColors.Tokens[kind].Color
}

// lineSpans are the parts of a line of a change: its code in colors, and what
// changed in it on a stronger ground.
func lineSpans(l *transcriptview.DiffLine, mark s.Color) []ui.Span {
	units := utf16.Encode([]rune(l.Text))
	cuts := []int{0, len(units)}
	for _, x := range l.Spans {
		cuts = append(cuts, x.S, x.E)
	}
	for _, w := range l.Words {
		cuts = append(cuts, w.S, w.E)
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	out := make([]ui.Span, 0, len(cuts))
	for i := 1; i < len(cuts); i++ {
		from, to := max(0, cuts[i-1]), min(cuts[i], len(units))
		if from >= to {
			continue
		}
		clr := tone.Text
		for _, x := range l.Spans {
			if x.S <= from && to <= x.E {
				clr = codeColor(x.K)
				break
			}
		}
		look := s.TextColor(clr)
		if slices.ContainsFunc(l.Words, func(w transcriptview.Range) bool { return w.S <= from && to <= w.E }) {
			look = s.Of(look, s.Background(mark))
		}
		out = append(out, ui.Span{Text: strings.ReplaceAll(string(utf16.Decode(units[from:to])), "\t", "    "), Style: look})
	}
	return out
}

// diffLines shows the lines of a change, at most most of them, and returns how
// many it shows.
func diffLines(d *transcriptview.Diff, most int) int {
	shown := 0
	for i, h := range d.Hunks {
		if i > 0 && shown < most {
			ui.Box().Style(s.Height(10))
		}
		was, is := h.OldStart, h.NewStart
		for j := range h.Lines {
			if shown >= most {
				return shown
			}
			shown++
			l := &h.Lines[j]
			n, bg, mark, sign := is, s.Transparent, s.Transparent, tone.Text3
			switch l.Op {
			case "+":
				bg, mark, sign = tone.Ok.Alpha(0.13), tone.Ok.Alpha(0.24), tone.Ok
				is++
			case "-":
				n, bg, mark, sign = was, tone.Err.Alpha(0.13), tone.Err.Alpha(0.24), tone.Err
				was++
			default:
				was++
				is++
			}
			diffLine(n, l, bg, mark, sign)
		}
	}
	if d.Truncated {
		txt("The rest of this change is in the terminal.", font.Small, tone.Text3).Style(s.Padding(8, 16, 0, 16))
	}
	return shown
}

func lineChange(d *transcriptview.Diff) string {
	if d == nil || d.Added+d.Removed == 0 {
		return ""
	}
	added, removed := "", ""
	if d.Added > 0 {
		added = plural(d.Added, "line", "lines") + " added"
	}
	if d.Removed > 0 {
		removed = plural(d.Removed, "line", "lines") + " removed"
	}
	return inWords(added, removed)
}

func diffLine(n int, l *transcriptview.DiffLine, bg, mark, sign s.Color) {
	words := l.Text
	switch l.Op {
	case "+":
		words = "Added: " + words
	case "-":
		words = "Removed: " + words
	}
	readsAs(ui.Row().Style(s.Padding(0, 16, 0, 8), s.Gap(8), s.Align(s.Start), s.Background(bg)), words).Children(func() {
		mono(itoa(n), fontCode, tone.Text3).Style(s.NoShrink(true), s.TextAlign(s.End), s.MinWidth(32)).Unselectable()
		mono(l.Op, fontCode, sign).Style(s.NoShrink(true), s.MinWidth(8)).Unselectable()
		ui.Spans(lineSpans(l, mark)).Style(monoFace(fontCode), s.TextColor(tone.Text), s.NoWrap(true))
	})
}
