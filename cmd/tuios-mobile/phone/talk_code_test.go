package phone

import (
	"strings"
	"testing"
)

func TestFencedCodeKeepsLanguageAndContents(t *testing.T) {
	text := "Example\n\n~~~go title\nvar n = 3\n~~~\n\n> ~~~js\n> let a = 2\n> ~~~"
	display, langs := plainFences(text)
	want := "Example\n\n~~~\nvar n = 3\n~~~\n\n> ~~~\n> let a = 2\n> ~~~"
	if display != want || langs[3] != "go" || langs[7] != "js" || len(langs) != 2 {
		t.Fatalf("source %q with languages %v", display, langs)
	}
	src := "\n\tvar x = 3\n/* a\ncomment */\n"
	spans := codeSpans("go", src)
	var got strings.Builder
	for _, s := range spans {
		got.WriteString(s.Text)
	}
	if len(spans) < 8 || got.String() != src {
		t.Fatalf("%d spans show %q", len(spans), got.String())
	}
}
