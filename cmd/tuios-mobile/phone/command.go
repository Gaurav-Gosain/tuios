package phone

import (
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui/syntax"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
)

var commandKinds = map[diffview.Class]syntax.TokenKind{
	diffview.Keyword: syntax.TokenKeyword, diffview.Type: syntax.TokenType, diffview.Func: syntax.TokenFunction, diffview.Builtin: syntax.TokenFunction,
	diffview.String: syntax.TokenString, diffview.Number: syntax.TokenNumber, diffview.Comment: syntax.TokenComment, diffview.Operator: syntax.TokenOperator,
	diffview.Preproc: syntax.TokenMeta, diffview.Tag: syntax.TokenTag, diffview.Attr: syntax.TokenAttribute,
}

// commandSpans are the lines of a shell command in colors. A script in a heredoc
// has the colors of its own language, so the scanner needs the whole command.
func commandSpans(cmd string) [][]ui.Span {
	cmd = strings.TrimRight(cmd, "\n")
	spans := diffview.CommandSpans(cmd)
	shown := diffview.ExpandTabs(cmd, spans)
	lines := [][]ui.Span{nil}
	for _, sp := range spans {
		clr := tone.Text
		if kind, ok := commandKinds[sp.Class]; ok {
			clr = codeColors.Tokens[kind].Color
		}
		for i, part := range strings.Split(shown[sp.Start:sp.End], "\n") {
			if i > 0 {
				lines = append(lines, nil)
			}
			if part != "" {
				lines[len(lines)-1] = append(lines[len(lines)-1], ui.Span{Text: part, Style: s.TextColor(clr)})
			}
		}
	}
	return lines
}

// commandText is a whole command as one text that wraps.
func commandText(cmd string) []ui.Span {
	var out []ui.Span
	for i, l := range commandSpans(cmd) {
		if i > 0 {
			out = append(out, ui.Span{Text: "\n"})
		}
		out = append(out, l...)
	}
	return out
}

func coded[V ui.SpansValue](spans V, f appui.Font) ui.Element {
	return ui.Spans(spans).Style(monoFace(f), s.TextColor(tone.Text))
}

// prompted puts the sign of the shell before the first line of a command, and
// keeps the others under it.
func prompted(i int, l []ui.Span) []ui.Span {
	sign := "  "
	if i == 0 {
		sign = "$ "
	}
	return append([]ui.Span{{Text: sign}}, l...)
}
