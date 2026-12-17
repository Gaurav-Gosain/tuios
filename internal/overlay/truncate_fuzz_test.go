package overlay

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/charmbracelet/x/ansi"
)

// FuzzTruncateFitsAndKeepsAPrefix holds Truncate to its contract: the result
// fits, a string that fits comes back as it is, the text kept is a prefix of
// the input, and at most one cell is lost to a wide character at the cut.
func FuzzTruncateFitsAndKeepsAPrefix(f *testing.F) {
	for _, s := range []string{
		"",
		"plain ascii text that runs past the budget",
		"wide 漢字 and emoji 😀 mixed into a line",
		"é combining marks é and ZWJ 👨‍👩‍👧 family",
		"flags 🇺🇸🇬🇧 and variation ☺️ ⌚︎ selectors",
		"\x1b[31mstyled\x1b[0m text with \x1b]8;;http://x\x1b\\a link\x1b]8;;\x1b\\ in it",
		"\x1b[38;2;1;2;3mtruecolor run that is long enough to cut\x1b[m",
	} {
		for _, w := range []int{1, 2, 3, 5, 8, 13, 21} {
			f.Add(s, w)
		}
	}
	f.Fuzz(func(t *testing.T, s string, w int) {
		if w > 300 || len(s) > 300 || !utf8.ValidString(s) {
			return
		}
		got := Truncate(s, w)
		if w <= 0 {
			if got != "" {
				t.Fatalf("Truncate(%q, %d) = %q, want empty", s, w, got)
			}
			return
		}
		sw, gw := ansi.StringWidth(s), ansi.StringWidth(got)
		if sw <= w {
			if got != s {
				t.Fatalf("Truncate(%q, %d) = %q, want the input", s, w, got)
			}
			return
		}
		if gw > w {
			t.Fatalf("Truncate(%q, %d) = %q, %d cells wide", s, w, got, gw)
		}
		if gw < w-1 {
			t.Fatalf("Truncate(%q, %d) = %q, only %d cells wide", s, w, got, gw)
		}
		kept := strings.TrimSuffix(visible(got), chromekit.Ellipsis())
		if !strings.HasPrefix(visible(s), kept) {
			t.Fatalf("Truncate(%q, %d) = %q, which is not a prefix of the input", s, w, got)
		}
	})
}

func visible(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, ansi.Strip(s))
}
