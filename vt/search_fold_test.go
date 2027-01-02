package vt

import (
	"regexp"
	"testing"
	"unicode"
)

// TestFoldSearchFindsWhatTheRegexpFinds holds the folding of a search to the
// one of (?i), for every character that has another case.
func TestFoldSearchFindsWhatTheRegexpFinds(t *testing.T) {
	for r := rune(1); r <= unicode.MaxRune; r++ {
		if r >= 0xd800 && r < 0xe000 {
			continue
		}
		folded := FoldSearch(string(r))
		for o := unicode.SimpleFold(r); o != r; o = unicode.SimpleFold(o) {
			if got := FoldSearch(string(o)); got != folded {
				t.Fatalf("%q and %q are equal without case and fold to %q and %q", r, o, folded, got)
			}
		}
		if low := FoldSearch(string(unicode.ToLower(r))); low != folded {
			t.Fatalf("%q folds to %q and its lower case to %q", r, folded, low)
		}
	}
	for _, c := range [][2]string{{"Ο ΔΡΟΜΟΣ", "δρομος"}, {"Οδυσσέας", "ΟΔΥΣΣΈΑΣ"}, {"Congreſs", "congress"}, {"300 \xe2\x84\xaa", "300 k"}} {
		if !regexp.MustCompile("(?i)" + c[1]).MatchString(c[0]) {
			t.Fatalf("the regexp does not find %q in %q", c[1], c[0])
		}
		e := NewEmulator(40, 3)
		_, _ = e.Write([]byte(c[0] + "\r\n\r\n\r\n\r\n\r\n"))
		hits := 0
		e.SearchScrollback(0, e.ScrollbackLen(), c[1], false, func(int, int, int) bool { hits++; return true })
		if hits != 1 {
			t.Errorf("%q found %d times in the history line %q, want 1", c[1], hits, c[0])
		}
		_ = e.Close()
	}
}

// TestFoldTableMatchesTheFullFold holds the table and the ranges without case
// to the full fold.
func TestFoldTableMatchesTheFullFold(t *testing.T) {
	for r := rune(-1); r <= unicode.MaxRune; r++ {
		if got, want := foldSearchRune(r), foldRuneSlow(r); got != want {
			t.Fatalf("U+%04X folds to U+%04X, the full fold says U+%04X", r, got, want)
		}
	}
}
