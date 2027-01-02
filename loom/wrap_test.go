package loom

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

func wrapByAtoms(spans []span, w int, mode wrapMode) []line {
	atoms := atomize(spans)
	var rows [][]atom
	var cur []atom
	curW, lastSpace := 0, -1
	push := func(soft bool) {
		if soft {
			for len(cur) > 0 && cur[len(cur)-1].g == " " {
				cur = cur[:len(cur)-1]
			}
		}
		rows = append(rows, cur)
		cur, curW, lastSpace = nil, 0, -1
	}
	for _, a := range atoms {
		if a.g == "\n" {
			push(false)
			continue
		}
		if mode != wrapNone && w > 0 && curW+a.w > w {
			switch {
			case a.g == " ":
				push(true)
				continue
			case mode == wrapWord && lastSpace >= 0:
				rest := append([]atom(nil), cur[lastSpace+1:]...)
				cur = cur[:lastSpace]
				push(true)
				cur = rest
				for _, r := range rest {
					curW += r.w
				}
			case len(cur) > 0:
				push(false)
			}
		}
		if a.g == " " && len(cur) == 0 && len(rows) > 0 && mode != wrapNone {
			if prev := rows[len(rows)-1]; len(prev) > 0 {
				continue
			}
		}
		cur = append(cur, a)
		curW += a.w
		if a.g == " " {
			lastSpace = len(cur) - 1
		}
	}
	if len(cur) > 0 || len(rows) == 0 {
		push(false)
	}
	out := make([]line, len(rows))
	for i, r := range rows {
		out[i] = joinAtoms(r, spans)
	}
	return out
}

// TestWrapAgreesWithTheAtoms compares wrap with the way that splits all text
// into graphemes, over short and long text, several spans and every mode.
func TestWrapAgreesWithTheAtoms(t *testing.T) {
	parts := []string{"", " ", "  ", "a", "word", "two words", "tail ", " head", "\t", "\n", "\n", "\n\n", "\r", "\r\n", "\x7f", "~", "é", "e" + string(rune(0x301)), string(rune(0x301)), "日本", "👍🏽", "a-b_c", "abcdefghijklmnop"}
	r := rand.New(rand.NewPCG(72, 4))
	for i := range 200000 {
		pick := len(parts)
		if i%2 == 0 {
			pick = 12
		}
		spans := make([]span, r.IntN(4))
		for i := range spans {
			for range r.IntN(9) {
				k := r.IntN(pick)
				if pick == 12 && k == 8 {
					k = 22
				}
				spans[i].text += parts[k]
			}
			if r.IntN(2) == 0 {
				spans[i].st.fg = "accent"
			}
		}
		w, mode := r.IntN(24)-1, wrapMode(r.IntN(3))
		if got, want := wrap(spans, w, mode), wrapByAtoms(spans, w, mode); !reflect.DeepEqual(got, want) {
			t.Fatalf("wrap(%q, %d, %d) =\n%q, want\n%q", spans, w, mode, got, want)
		}
	}
}
