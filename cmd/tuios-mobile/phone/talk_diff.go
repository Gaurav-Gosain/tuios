package phone

import (
	"math"
	"slices"
	"strings"
	"unicode/utf16"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown"
	"github.com/Gaurav-Gosain/mygo/v2/ui/syntax"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

var codeColors = readableCode()

// readableCode are the colors of code. On the green and the red of a changed line
// each one stays readable in the light theme.
func readableCode() *markdown.CodeColors {
	out := *markdown.DefaultCodeColors()
	for i := range out.Tokens {
		if light, dark, ok := out.Tokens[i].Color.Pair(); ok {
			out.Tokens[i].Color = s.LightDark(readable(light), dark)
		}
	}
	return &out
}

// readable makes a color of the light theme darker until small text in it has a
// contrast of 4.5 on the strongest ground of a change.
func readable(c s.Color) s.Color {
	ink := col(appui.Light.Text)
	for mix := float32(0); mix <= 1; mix += 0.05 {
		now, clear := c.Mix(ink, mix), true
		for _, sign := range []s.Color{col(appui.Light.Ok), col(appui.Light.Err)} {
			under := sign.Alpha(0.24).Over(sign.Alpha(0.13).Over(col(appui.Light.Ground)))
			clear = clear && contrastOf(now, under) >= 4.5
		}
		if clear {
			return now
		}
	}
	return ink
}

func contrastOf(x, y s.Color) float64 {
	light := func(c s.Color) float64 {
		part := func(v uint8) float64 {
			f := float64(v) / 255
			if f <= 0.04045 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		return 0.2126*part(c.R) + 0.7152*part(c.G) + 0.0722*part(c.B) + 0.05
	}
	a, b := light(x), light(y)
	return max(a, b) / min(a, b)
}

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
