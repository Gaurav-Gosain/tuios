package vt

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// TestStandaloneWidthMatchesTheClusterRules holds every character of the fast
// path to the width and the joins that the cluster library gives it.
func TestStandaloneWidthMatchesTheClusterRules(t *testing.T) {
	joiner, acute, flag := string(rune(0x200d)), string(rune(0x301)), string(rune(0x1f1e6))
	before := []string{
		"a", " ", "é", "я", "世", "👨", "👨" + joiner, "क", "क्", "क्" + joiner, "가", "각",
		flag, "e" + acute, "ก", "ാ", "─",
	}
	n := 0
	for r := rune(0x80); r < 0x20000; r++ {
		w := fastStandaloneWidth(r)
		if w == 0 {
			continue
		}
		n++
		s := string(r)
		if c, cw := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth); c != s || cw != w {
			t.Errorf("U+%04X: the fast path says %d, the library says %d", r, w, cw)
		}
		for _, b := range before {
			if c, _ := ansi.FirstGraphemeCluster(b+s, ansi.GraphemeWidth); len(c) > len(b) {
				t.Errorf("U+%04X joins %q before it", r, b)
			}
		}
		for _, a := range []string{"a", "я", "世", "👩", "─"} {
			if c, cw := ansi.FirstGraphemeCluster(s+a, ansi.GraphemeWidth); c != s || cw != w {
				t.Errorf("U+%04X joins %q after it", r, a)
			}
		}
	}
	if n < 40000 {
		t.Fatalf("the fast path knows %d characters, want at least 40000", n)
	}
}
