package diffview

import "strings"

// CommandSpans covers the exact bytes on screen, including plain text and
// line separators. The thread shows newlines as control pictures. Approval
// summaries can have spaces in their place. In that case only infer a body
// when a matching delimiter ends the summary.
func CommandSpans(text string) []Span {
	sep := "\n"
	if !strings.Contains(text, sep) && strings.Contains(text, "␊") {
		sep = "␊"
	}
	lines := strings.Split(text, sep)
	if len(lines) == 1 {
		if _, tail, ok := strings.Cut(text, "<<"); ok {
			tail = strings.TrimLeft(tail, "- \t")
			word, body, _ := strings.Cut(tail, " ")
			end := strings.Trim(word, "'\"\\")
			if content, ok := strings.CutSuffix(body, " "+end); ok && end != "" {
				lines = []string{text[:len(text)-len(body)-1], content, end}
			}
		}
	}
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
