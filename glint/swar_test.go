package glint

import (
	"strings"
	"testing"
)

func FuzzSWAR(f *testing.F) {
	f.Add("  \t abc_9é+ x")
	f.Add("aaaaaaaaaaaaaaaaaaaa(")
	f.Add("\x7f\x80\xff@[`{/:")
	f.Fuzz(func(t *testing.T, s string) {
		for i := 0; i <= len(s); i++ {
			want := i
			for want < len(s) && (s[want] == ' ' || s[want] == '\t') {
				want++
			}
			if got := spaceEnd(s, i); got != want {
				t.Fatalf("spaceEnd(%q, %d) = %d, want %d", s, i, got, want)
			}
			want = i
			for want < len(s) && isWord(s[want]) {
				want++
			}
			if got := wordEnd(s, i); got != want {
				t.Fatalf("wordEnd(%q, %d) = %d, want %d", s, i, got, want)
			}
		}
	})
}

func TestSWARAllBytes(t *testing.T) {
	for c := 0; c < 256; c++ {
		s := strings.Repeat(string([]byte{byte(c)}), 9)
		if got, want := wordEnd(s, 0) == 9, isWord(byte(c)); got != want {
			t.Errorf("byte %#x: word %v, want %v", c, got, want)
		}
		if got, want := spaceEnd(s, 0) == 9, c == ' ' || c == '\t'; got != want {
			t.Errorf("byte %#x: space %v, want %v", c, got, want)
		}
	}
}
