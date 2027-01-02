package loom

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// TestWrapFastPath compares wrap with the way that splits all text into
// graphemes, over short and long text, several spans and every wrap mode.
func TestWrapFastPath(t *testing.T) {
	parts := []string{"", " ", "  ", "a", "word", "two words", "tail ", " head", "\t", "\n", "\r", "\x7f", "~", "é", "e" + string(rune(0x301)), string(rune(0x301)), "日本", "👍🏽", "a-b_c"}
	r := rand.New(rand.NewPCG(72, 4))
	fast := 0
	for range 40000 {
		spans := make([]span, r.IntN(4))
		for i := range spans {
			for range r.IntN(4) {
				spans[i].text += parts[r.IntN(len(parts))]
			}
			if r.IntN(2) == 0 {
				spans[i].st.fg = "accent"
			}
		}
		w, mode := r.IntN(24)-1, wrapMode(r.IntN(3))
		if fitsOneLine(spans, w, mode) {
			fast++
		}
		if got, want := wrap(spans, w, mode), wrapAtoms(spans, w, mode); !reflect.DeepEqual(got, want) {
			t.Fatalf("wrap(%q, %d, %d) = %q, want %q", spans, w, mode, got, want)
		}
	}
	if fast < 4000 {
		t.Errorf("only %d of 40000 texts took the fast way", fast)
	}
}
