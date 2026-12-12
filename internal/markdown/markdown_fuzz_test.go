package markdown

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// FuzzParse reads arbitrary text as an agent's message. Parse and Inline
// must not panic, every rune a run shows must come from the input (a soft
// break shows as a space, and an image shows as its placeholder words, see
// imageWords), the blocks hold no more than the input (tabs and invalid bytes
// aside), a table holds at most maxTableCells cells, and a text at the size
// bound reads well inside a frame's budget.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"**Navigate & understand**\n- Read `vt/`, `tml/`\n- [x] done\n\n1. one\n   - two\n",
		"# Title\n\n> quote *em* and **strong** and ~~gone~~\n\n```go\nfunc main() {}\n```\n",
		"| a | b |\n|:-|-:|\n| `x|y` | [l](https://e.com \"t\") |\n",
		"see https://tuios.dev/docs, <https://a.b> and <me@x.org>; snake_case_name and 2 * 3 * 4\n",
		"Setext\n===\n\ntext  \nhard\\\nbreak\n\n    indented code\n\n***\n",
		strings.Repeat("*a _b [c `d ", 400),
		strings.Repeat("> - ", 50) + "deep",
		"~~~\nunclosed fence",
		"a ![x](y) b, and ![a long alt text that runs well past the forty runes it may keep](z)",
		"<img alt=\"pic\"> and <a href=\"u\"><img alt=\"q\"></a>",
		"<img alt=\"*b* and `c`\"> <img alt=\"*yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy* zz\">",
		"<img alt=\"a]bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\">",
		"[[Done]] ok\n- [[Failed: 3 tests]] `[[Done]]`\n[[" + strings.Repeat("x", 40) + "]] [[open \\[[Done]] [[ Done ]]\n",
		strings.Repeat("|a", 4000) + "\n" + strings.Repeat("|-", 4000) + "\n" + strings.Repeat("|\n", 8000),
		"|a|b|\n|-|-|\n" + strings.Repeat("|\n", 16000),
		strings.Repeat("|a", 65) + "|\n" + strings.Repeat("|-", 65) + "|\n|b|\n",
		strings.Repeat("|a", 64) + "|\n" + strings.Repeat("|-", 64) + "|\n" + strings.Repeat("|b|\n", 70),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		start := time.Now()
		blocks, _ := Parse(src)
		var walk func([]Block)
		size := 0
		walk = func(bs []Block) {
			for _, b := range bs {
				if b.Kind == Table && (len(b.Header) > maxTableCols || len(b.Header)*(len(b.Rows)+1) > maxTableCells) {
					t.Fatalf("a table of %d columns and %d rows is past the bounds", len(b.Header), len(b.Rows))
				}
				size += len(b.Text)
				for _, l := range b.Lines {
					size += len(l)
				}
				texts := []string{b.Text}
				texts = append(texts, b.Header...)
				for _, r := range b.Rows {
					texts = append(texts, r...)
				}
				for _, s := range texts[1:] {
					size += len(s)
				}
				for _, s := range texts {
					open := false
					for _, r := range Inline(s) {
						for _, c := range withoutImageWords(r.Text, &open) {
							if c != ' ' && c != '\n' && !strings.ContainsRune(src, c) && c != '�' {
								t.Fatalf("run %q shows %q, which the input does not hold", r.Text, c)
							}
						}
					}
				}
				walk(b.Children)
			}
		}
		walk(blocks)
		if size > 4*len(src)+64 {
			t.Fatalf("the blocks hold %d bytes of a %d-byte text", size, len(src))
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("reading %d bytes took %v", len(src), d)
		}
	})
}

var imagePlaceholder = regexp.MustCompile(`\[Image: ([^\]]*?)\x{2026}?\]`)

func withoutImageWords(s string, open *bool) string {
	if *open {
		if i := strings.IndexByte(s, ']'); i >= 0 {
			s = strings.TrimSuffix(s[:i], "\u2026") + s[i+1:]
			*open = false
		}
	}
	s = strings.ReplaceAll(s, "[Image: image]", "")
	s = imagePlaceholder.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, "\u2026]", "]")
	if strings.Contains(s, "[Image: ") {
		s = strings.ReplaceAll(s, "[Image: ", "")
		*open = true
	}
	return s
}
