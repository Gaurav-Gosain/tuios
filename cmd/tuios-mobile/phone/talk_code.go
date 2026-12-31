package phone

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown/parser"
	"github.com/Gaurav-Gosain/mygo/v2/ui/syntax"
)

// The Markdown view tokenizes before it calls its code hook. Leave the
// fences in the display copy, with their languages indexed by source line.
func plainFences(text string) (string, map[int]string) {
	if !strings.Contains(text, "```") && !strings.Contains(text, "~~~") {
		return text, nil
	}
	d := parser.Parse(text)
	var out strings.Builder
	langs := map[int]string{}
	from, line := 0, 1
	for i := 1; i < d.Len(); i++ {
		b := d.Block(i)
		if b.Kind != parser.CodeBlock || !b.Fenced || b.Language() == "" {
			continue
		}
		line += strings.Count(text[from:b.Start], "\n")
		langs[line] = b.Language()
		end := b.Start
		for end < len(text) && text[end] == text[b.Start] {
			end++
		}
		out.WriteString(text[from:end])
		info, _, _ := strings.Cut(text[end:], "\n")
		from = end + len(info)
	}
	if from == 0 {
		return text, nil
	}
	out.WriteString(text[from:])
	return out.String(), langs
}

func codeSpans(language, text string) []ui.Span {
	l := syntax.LanguageNamed(language)
	if l == nil || l.Tokenizer == nil {
		return nil
	}
	var state uint64
	var tokens []syntax.Token
	var spans []ui.Span
	for line := range strings.SplitSeq(text, "\n") {
		if len(spans) > 0 {
			spans = append(spans, ui.Span{Text: "\n"})
		}
		tokens, state = l.Tokenizer.Tokenize(line, state, tokens[:0])
		at := 0
		for _, token := range tokens {
			end := min(len(line), token.End)
			if end <= at {
				continue
			}
			clr := codeColors.Tokens[token.Kind].Color
			if !clr.IsSet() {
				clr = codeColors.Text
			}
			spans = append(spans, ui.Span{Text: line[at:end], Style: s.TextColor(clr)})
			at = end
		}
		if at < len(line) || line == "" {
			spans = append(spans, ui.Span{Text: line[at:]})
		}
	}
	return spans
}

func (a *App) coloredCode(language, text string) {
	spans := ui.NewSignalFunc([]ui.Span{{Text: text}}, nil)
	c := ui.Current()
	gone := false
	ui.OnCleanup(func() { gone = true })
	go func() {
		if colored := codeSpans(language, text); colored != nil {
			c.Post(func() {
				if !gone {
					spans.Set(colored)
				}
			})
		}
	}()
	size := ui.Untrack(textSize(font.Body))
	pad := size * .85
	withMark(column(s.Font(MonoFont), s.FontSize(size*font.Command.Size/font.Body.Size), s.LineHeight(1.5), s.TabSize(4), s.Overflow(s.ScrollX)), MarkWide).Children(func() {
		column(s.Padding(size*.25, pad, pad, pad), s.NoShrink(true), s.Align(s.Start)).Children(func() { ui.Spans(spans).Style(s.NoWrap(true)).Selectable() })
	})
}
