package theme

import (
	"strings"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/diffview"
)

// CodeFont keeps byte columns aligned when the preferred family is missing.
func CodeFont(family string) string {
	if family == "" {
		family = "JetBrainsMono Nerd Font Mono"
	}
	return family + ", Menlo, monospace"
}

// TabWidth is the column width used to render tabs in code previews and diffs.
const TabWidth = 4

// ExpandTabs replaces tab characters with spaces aligned to width-column stops
// and returns the expanded text together with a byte-offset table mapping each
// byte index in line (0..len(line)) to its byte offset in the expanded string.
func ExpandTabs(line string, width int) (string, []int) {
	if width <= 0 {
		width = TabWidth
	}
	if !strings.ContainsRune(line, '\t') {
		return line, nil
	}
	var b strings.Builder
	b.Grow(len(line) + 16)
	pos := make([]int, len(line)+1)
	col := 0
	for i := 0; i < len(line); {
		pos[i] = b.Len()
		if line[i] == '\t' {
			pad := width - (col % width)
			for range pad {
				b.WriteByte(' ')
			}
			col += pad
			i++
			continue
		}
		_, sz := utf8.DecodeRuneInString(line[i:])
		if sz <= 0 {
			sz = 1
		}
		for k := 1; k < sz && i+k < len(line); k++ {
			pos[i+k] = b.Len()
		}
		b.WriteString(line[i : i+sz])
		col++
		i += sz
	}
	pos[len(line)] = b.Len()
	return b.String(), pos
}

// SyntaxColor returns a Dusk light/dark syntax color for class with >= 4.5:1
// contrast on both dark and light panes.
func SyntaxColor(c diffview.Class) s.Color {
	switch c {
	case diffview.Keyword:
		return s.LightDark(s.Hex("#6d38d8"), s.Hex("#c59ef7"))
	case diffview.Type:
		return s.LightDark(s.Hex("#0e6b8a"), s.Hex("#78d4ea"))
	case diffview.Func:
		return s.LightDark(s.Hex("#1e5cc2"), s.Hex("#8cb8ff"))
	case diffview.Builtin:
		return s.LightDark(s.Hex("#0b6e66"), s.Hex("#6fd9c8"))
	case diffview.String:
		return s.LightDark(s.Hex("#1d6f3d"), s.Hex("#8fe0a8"))
	case diffview.Number:
		return s.LightDark(s.Hex("#96385f"), s.Hex("#ffabc6"))
	case diffview.Comment:
		return s.LightDark(s.Hex("#645f75"), s.Hex("#9b95b0"))
	case diffview.Operator:
		return s.LightDark(s.Hex("#8f357c"), s.Hex("#e7a3d9"))
	case diffview.Punct:
		return s.LightDark(s.Hex("#555068"), s.Hex("#b5b0c7"))
	case diffview.Preproc:
		return s.LightDark(s.Hex("#754897"), s.Hex("#dab4ff"))
	case diffview.Tag:
		return s.LightDark(s.Hex("#a82c4f"), s.Hex("#f28fa8"))
	case diffview.Attr:
		return s.LightDark(s.Hex("#275c92"), s.Hex("#96caff"))
	case diffview.Heading:
		return s.LightDark(s.Hex("#1e5cc2"), s.Hex("#8cb8ff"))
	case diffview.Meta:
		return s.LightDark(s.Hex("#645f75"), s.Hex("#9b95b0"))
	default:
		l, d := PalettesOf(Hue.Peek(), AccentHue.Peek())
		return s.LightDark(l.Text, d.Text)
	}
}

// CodeSpans expands tabs to 4-column stops and converts diffview syntax spans
// into ui.Span runs suitable for ui.Spans.
func CodeSpans(line string, spans []diffview.Span) []ui.Span {
	return CodeSpansTabs(line, spans, TabWidth)
}

// CodeSpansTabs expands tabs to tabWidth-column stops and converts diffview
// syntax spans into ui.Span runs suitable for ui.Spans.
func CodeSpansTabs(line string, spans []diffview.Span, tabWidth int) []ui.Span {
	if tabWidth <= 0 {
		tabWidth = TabWidth
	}
	expanded, pos := ExpandTabs(line, tabWidth)
	if expanded == "" {
		return []ui.Span{{Text: " "}}
	}
	plainColor := SyntaxColor(diffview.Plain)
	if len(spans) == 0 {
		return []ui.Span{{Text: expanded, Style: s.TextColor(plainColor)}}
	}
	mapOff := func(off int) int {
		if off < 0 {
			return 0
		}
		if pos == nil {
			return min(off, len(expanded))
		}
		if off >= len(pos) {
			return len(expanded)
		}
		return pos[off]
	}
	out := make([]ui.Span, 0, len(spans)*2+1)
	cursor := 0
	for _, sp := range spans {
		a, b := mapOff(sp.Start), mapOff(sp.End)
		if b <= cursor || a >= len(expanded) {
			continue
		}
		if a < cursor {
			a = cursor
		}
		if a > cursor {
			out = append(out, ui.Span{Text: expanded[cursor:a], Style: s.TextColor(plainColor)})
		}
		if b > a {
			st := s.TextColor(SyntaxColor(sp.Class))
			if sp.Class == diffview.Comment {
				st = s.Of(st, s.Italic(true))
			}
			out = append(out, ui.Span{Text: expanded[a:b], Style: st})
		}
		cursor = b
	}
	if cursor < len(expanded) {
		out = append(out, ui.Span{Text: expanded[cursor:], Style: s.TextColor(plainColor)})
	}
	if len(out) == 0 {
		return []ui.Span{{Text: expanded, Style: s.TextColor(plainColor)}}
	}
	return out
}
