//go:build ghostty

package vt

import (
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestGhosttySearchBatch(t *testing.T) {
	g := newGhosttyTerminal(32, 3, 1100)
	defer g.Close()
	_, _ = g.Write([]byte(strings.Repeat("aaaa token  token\r\n", 1150) +
		"\x1b[31mtoken\x1b[m TOKEN\r\n界token\r\n" + strings.Repeat("a", 31) + "界token\r\nend\r\n\r\n"))
	if n := g.ScrollbackLen(); n != 1100 {
		t.Fatal(n)
	}
	for _, tc := range []struct {
		q     string
		fold  bool
		limit int
	}{
		{"aa", false, 9999}, {"token", false, 1025}, {"token", true, 9999},
		{"token", false, 9999}, {"token ", false, 9999}, {"界", false, 9999},
		{"missing", false, 9999}, {"aa", false, 1},
	} {
		var got, want [][3]int
		add := func(dst *[][3]int) func(int, int, int) bool {
			return func(i, x, end int) bool {
				*dst = append(*dst, [3]int{i, x, end})
				return len(*dst) < tc.limit
			}
		}
		m := newLineMatcher(tc.q, tc.fold)
		g.ScrollbackText(7, 1200, func(i, width int, cells []TextCell) bool {
			return m.matchText(i, width, cells, add(&want))
		})
		g.SearchScrollback(7, 1200, tc.q, !tc.fold, add(&got))
		if !slices.Equal(got, want) {
			t.Errorf("%+v: got %d matches, want %d, or positions differ", tc, len(got), len(want))
		}
	}
}

func TestGhosttySearchCallsPerBlock(t *testing.T) {
	g := newGhosttyTerminal(80, 3, 600)
	defer g.Close()
	_, _ = g.Write([]byte(strings.Repeat("row123\r\n", 550)))
	if g.ScrollbackLen() < historyReadBlock {
		t.Fatal(g.ScrollbackLen())
	}
	before := runtime.NumCgoCall()
	g.SearchScrollback(0, historyReadBlock, "none", true, func(int, int, int) bool {
		t.Fatal("unexpected match")
		return false
	})
	if n := runtime.NumCgoCall() - before; n > 100 {
		t.Errorf("one block used %d cgo calls", n)
	}
}
