package diffview

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// CommandSpans covers the exact bytes on screen, including plain text and
// line separators. The thread shows newlines as control pictures.
// A one-line summary cannot recover the original indentation.
func CommandSpans(text string) []Span {
	sep := "\n"
	if !strings.Contains(text, sep) && strings.Contains(text, "␊") {
		sep = "␊"
	}
	lines := strings.Split(text, sep)
	var out []Span
	at, base := 0, 0
	for i, row := range HighlightLang("bash", lines) {
		for _, sp := range row {
			sp.Start += base
			sp.End += base
			if at < sp.Start {
				out = append(out, Span{at, sp.Start, Plain})
			}
			out = append(out, sp)
			at = sp.End
		}
		base += len(lines[i]) + len(sep)
	}
	if at < len(text) {
		out = append(out, Span{at, len(text), Plain})
	}
	return out
}

// ExpandTabs draws tabs at eight-column stops and moves the command spans
// in place. Scan first because <<- strips leading tabs but not spaces.
func ExpandTabs(text string, spans []Span) string {
	if !strings.Contains(text, "\t") {
		return text
	}
	var b strings.Builder
	col, start, last := 0, 0, 0
	for i, r := range text {
		if len(spans) > 0 && spans[0].End == i {
			end := b.Len() + i - last
			spans[0].Start, spans[0].End = start, end
			start, spans = end, spans[1:]
		}
		if r == '\t' {
			b.WriteString(text[last:i])
			n := 8 - col%8
			b.WriteString("        "[:n])
			last, col = i+1, col+n
		} else if r == '\n' {
			col = 0
		} else {
			col += ansi.StringWidth(string(r))
		}
	}
	b.WriteString(text[last:])
	if len(spans) > 0 {
		spans[0].Start, spans[0].End = start, b.Len()
	}
	return b.String()
}
