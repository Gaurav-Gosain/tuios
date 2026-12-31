package phone

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown/parser"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func FuzzConversation(f *testing.F) {
	for _, text := range []string{
		"~~~go\rvar x = 1\r~~~\r\r~~~js\rlet x = 5\r~~~",
		"> ```go\r\n> x := 42\r\n> ```",
		"| Heading | 日本語 |\n|:--|--:|\n|a \\| b|[link](https://example.com)|",
		"![photo](file.png)\n\n- [x] **done**\n\nsee src/main.go:24",
		"\n\n### Notes\n\n\tline\n\n",
	} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 16384 {
			t.Skip()
		}
		src, langs := plainFences(text)
		if len(src) > len(text) {
			t.Fatal("The display copy grew when it lost the language labels.")
		}
		d := parser.Parse(src)
		for i := 1; i < d.Len(); i++ {
			b := d.Block(i)
			switch b.Kind {
			case parser.Paragraph, parser.Heading, parser.TableCell:
				_ = parser.PlainText(d.Inlines(i))
			}
		}
		for _, lang := range langs {
			spans := codeSpans(lang, text)
			if spans == nil {
				continue
			}
			var out strings.Builder
			for _, span := range spans {
				out.WriteString(span.Text)
			}
			if out.String() != text {
				t.Fatal("The colored code changed the text.")
			}
			break
		}
		_ = places(text)
		_ = linesOf(transcriptview.PersonText(text), 240, 16)
	})
}
