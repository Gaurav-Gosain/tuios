package bench

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cellstr"
)

type copyFn struct {
	name string
	cut  func(s string, n int) string
}

// The truncate copies in tuios today, each asked to fit s into n cells with
// an ellipsis where it takes one.
var copies = []copyFn{
	{"app truncateMeasured", func(s string, n int) string { o, _ := appTruncateMeasured(s, n); return o }},
	{"overlay.Truncate", overlayTruncate},
	{"loom truncate", func(s string, n int) string { return loomTruncate(s, n, "…") }},
	{"plot truncate", func(s string, n int) string { return plotTruncate(s, n, "…") }},
	{"session truncateCells", sessionTruncateCells},
	{"app truncateRunes", appTruncateRunes},
	{"webshell ellipsize", webshellEllipsize},
	{"ansi.Truncate", func(s string, n int) string { return ansi.Truncate(s, n, "…") }},
	{"cellstr.Cut", func(s string, n int) string { return cellstr.Cut(s, n, "…") }},
}

type cutCase struct {
	name string
	s    string
	n    int
}

var cutCases = []cutCase{
	{"CJK, 5 cells", "日本語テキスト", 5},
	{"emoji ZWJ family, 3 cells", "ab👨‍👩‍👧cd", 3},
	{"combining mark at the cut", "abcde" + "\u0301" + "fgh", 5},
	{"SGR colour, 6 cells", "\x1b[31mhello world\x1b[0m after", 6},
	{"hyperlink, 6 cells", "\x1b]8;;https://tuios.dev\x1b\\tuios.dev\x1b]8;;\x1b\\ rest", 6},
	{"tab inside, 4 cells", "a\tbcdef", 4},
	{"tail wider than n, 1 cell", "hello", 1},
	{"wide char on the edge, 4 cells", "ab日本", 4},
	{"invalid UTF-8, 3 cells", "ab\xffcd", 3},
	{"fits exactly", "hello", 5},
}

// problems lists what is wrong with out as a cut of s to n cells.
func problems(s, out string, n int) string {
	var p []string
	if w := ansi.StringWidth(out); w > n {
		p = append(p, fmt.Sprintf("width %d > %d", w, n))
	}
	if ansi.StringWidth(s) > n && ansi.StringWidth(out) < n-1 && n > 1 {
		p = append(p, fmt.Sprintf("only %d cells", ansi.StringWidth(out)))
	}
	if strings.Contains(s, "\x1b[0m") && strings.Contains(out, "\x1b[31m") && !strings.Contains(out, "\x1b[0m") {
		p = append(p, "colour left open")
	}
	if strings.Contains(out, "\x1b]8;;https") && strings.Count(out, "\x1b]8;;") < 2 {
		p = append(p, "link left open")
	}
	if strings.Contains(s, "\x1b") && !strings.Contains(out, "\x1b") && strings.ContainsAny(out, "[]") {
		p = append(p, "escape bytes printed as text")
	}
	stripped := strings.TrimSuffix(ansi.Strip(out), "…")
	if strings.Contains(s, "e\u0301") && strings.HasSuffix(stripped, "e") {
		p = append(p, "split a cluster")
	}
	if strings.Contains(s, "👨\u200d") && strings.Contains(stripped, "👨") && !strings.Contains(stripped, "👧") {
		p = append(p, "split a cluster")
	}
	return strings.Join(p, ", ")
}

// TestCutDifferences runs every copy on every case and prints a table of
// what each one gets wrong. cellstr.Cut must get nothing wrong.
func TestCutDifferences(t *testing.T) {
	var b strings.Builder
	b.WriteString("| Case |")
	for _, c := range copies {
		b.WriteString(" " + c.name + " |")
	}
	b.WriteString("\n|---|")
	for range copies {
		b.WriteString("---|")
	}
	b.WriteString("\n")
	for _, cc := range cutCases {
		b.WriteString("| " + cc.name + " |")
		for _, c := range copies {
			out := c.cut(cc.s, cc.n)
			p := problems(cc.s, out, cc.n)
			if p == "" {
				p = "ok"
			}
			b.WriteString(" " + p + " |")
			if c.name == "cellstr.Cut" && p != "ok" {
				t.Errorf("%s: cellstr.Cut(%q, %d) = %q: %s", cc.name, cc.s, cc.n, out, p)
			}
		}
		b.WriteString("\n")
	}
	t.Log("\n" + b.String())
}

var inputs = []struct{ name, s string }{
	{"ascii120", strings.Repeat("the quick brown fox ", 6)},
	{"sgr200", strings.Repeat("\x1b[38;2;200;100;50mcolored\x1b[0m \x1b[1mbold\x1b[22m text ", 10)},
	{"cjkemoji", strings.Repeat("日本語のテキスト 👍🏽 café ", 6)},
	{"short-fits", "Settings"},
}

var (
	sink  string
	isink int
	lsink []string
)

func BenchmarkWidth(b *testing.B) {
	for _, in := range inputs {
		b.Run("ansi.StringWidth/"+in.name, func(b *testing.B) {
			for b.Loop() {
				isink = ansi.StringWidth(in.s)
			}
		})
		b.Run("lipgloss.Width/"+in.name, func(b *testing.B) {
			for b.Loop() {
				isink = lipgloss.Width(in.s)
			}
		})
		b.Run("app.lineWidth/"+in.name, func(b *testing.B) {
			for b.Loop() {
				isink = appLineWidth(in.s)
			}
		})
		b.Run("loom.width/"+in.name, func(b *testing.B) {
			for b.Loop() {
				isink = loomWidth(in.s)
			}
		})
		b.Run("cellstr.Width/"+in.name, func(b *testing.B) {
			for b.Loop() {
				isink = cellstr.Width(in.s)
			}
		})
	}
}

func BenchmarkCut(b *testing.B) {
	for _, in := range inputs {
		b.Run("app.truncateMeasured/"+in.name, func(b *testing.B) {
			for b.Loop() {
				sink, _ = appTruncateMeasured(in.s, 40)
			}
		})
		b.Run("overlay.Truncate/"+in.name, func(b *testing.B) {
			for b.Loop() {
				sink = overlayTruncate(in.s, 40)
			}
		})
		b.Run("loom.truncate/"+in.name, func(b *testing.B) {
			for b.Loop() {
				sink = loomTruncate(in.s, 40, "…")
			}
		})
		b.Run("ansi.Truncate/"+in.name, func(b *testing.B) {
			for b.Loop() {
				sink = ansi.Truncate(in.s, 40, "…")
			}
		})
		b.Run("cellstr.Cut/"+in.name, func(b *testing.B) {
			for b.Loop() {
				sink = cellstr.Cut(in.s, 40, "…")
			}
		})
	}
}

func BenchmarkWrap(b *testing.B) {
	for _, in := range inputs {
		b.Run("ansi.Wrap/"+in.name, func(b *testing.B) {
			for b.Loop() {
				sink = ansi.Wrap(in.s, 30, "")
			}
		})
		b.Run("cellstr.Wrap/"+in.name, func(b *testing.B) {
			for b.Loop() {
				lsink = cellstr.Wrap(in.s, 30, cellstr.WrapOptions{})
			}
		})
	}
}
