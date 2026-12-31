//go:build ghostty

package vt

import (
	"fmt"
	"strings"
	"testing"
)

// TestGhosttyScrollbackKeepsTheLinesAskedFor pins the byte budget handed to
// libghostty. Without it the library's default of 10 000 bytes bound the
// history first, and a 207-column pane kept about 400 lines of 10 000.
func TestGhosttyScrollbackKeepsTheLinesAskedFor(t *testing.T) {
	for _, cols := range []int{80, 207} {
		const want = 10000
		term := NewWithScrollback(cols, 24, want)
		for i := range 2 * want {
			_, _ = term.Write([]byte(fmt.Sprintf("%d\r\n", i)))
		}
		got := term.ScrollbackLen()
		term.Close()
		if got < want*9/10 || got > want*12/10 {
			t.Errorf("%d columns: %d scrollback lines held, want about %d", cols, got, want)
		}
	}
}

func TestGhosttyScrollCacheIsBounded(t *testing.T) {
	g := NewGhosttyTerminal(80, 24)
	defer g.Close()
	for i := range 2000 {
		_, _ = g.Write([]byte(fmt.Sprintf("%d\r\n", i)))
	}
	n := g.ScrollbackLen()
	if n < 1000 {
		t.Fatalf("only %d lines of history, the walk below proves nothing", n)
	}
	for i := range n {
		_ = g.ScrollbackLine(i)
	}
	if held := len(g.scrollCache); held > ghosttyScrollCacheCap {
		t.Fatalf("history cache holds %d decoded lines after a walk of %d, want at most %d", held, n, ghosttyScrollCacheCap)
	}
}

func TestGhosttyTrimMatchesEmulator(t *testing.T) {
	for _, cols := range []int{10, 80, 207} {
		t.Run(fmt.Sprint(cols), func(t *testing.T) {
			const limit = 5
			p := &diffPair{pure: NewEmulator(cols, 3), gh: newGhosttyTerminal(cols, 3, limit)}
			defer p.gh.Close()
			p.pure.SetScrollbackMaxLines(limit)
			check := func(stage string) {
				t.Helper()
				want, got := p.pure.SemanticMarkers(), p.gh.SemanticMarkers()
				if got.Trimmed() != want.Trimmed() {
					t.Fatalf("%s: trimmed %d, want %d", stage, got.Trimmed(), want.Trimmed())
				}
				a, b := got.All(), want.All()
				if len(a) != len(b) {
					t.Fatalf("%s: marks %v, want %v", stage, a, b)
				}
				for i, m := range a {
					if m.AbsLine != b[i].AbsLine || m.Col != b[i].Col || m.Type != b[i].Type {
						t.Fatalf("%s: mark %v, want %v", stage, m, b[i])
					}
				}
				p.compareScrollback(t, stage, 0)
			}
			const mark = "\x1b]133;A\x07"
			p.write(t, []byte(strings.Repeat("\n", 32000)))
			check("large write")
			p.write(t, []byte(mark+"old\r\n"+strings.Repeat("abc\r\n", 32000)))
			check("evicted mark")
			for i := range 12 {
				p.write(t, []byte(fmt.Sprintf("%srow%d\r\n", mark, i)))
				check("marked output")
			}
			p.write(t, []byte("\x1b[?1049h"+strings.Repeat("alt\r\n", 3000)+"\x1b[?1049l"))
			check("alternate screen")
			for _, h := range []int{2, 4} {
				p.pure.Resize(cols, h)
				p.gh.Resize(cols, h)
				check("resize")
			}
			p.pure.Resize(cols+2, 4)
			p.gh.Resize(cols+2, 4)
			check("width")
			p.write(t, []byte("next\r\n"+mark+"last\r\n\x1b[3J"))
			check("erase history")
			p.write(t, []byte(strings.Repeat("again\r\n", 20)+mark+"end"))
			p.pure.ClearScrollback()
			p.gh.ClearScrollback()
			check("clear history")
		})
	}
}

func TestGhosttyNumberedHistory(t *testing.T) {
	for _, cols := range []int{10, 80, 207} {
		t.Run(fmt.Sprint(cols), func(t *testing.T) {
			g := newGhosttyTerminal(cols, 4, 7)
			defer g.Close()
			check := func(want int64) {
				t.Helper()
				base, ok := g.ScrollbackBase()
				if !ok || base+int64(g.ScrollbackLen()) != want {
					t.Fatalf("base %d, numbered %v, length %d, want end %d", base, ok, g.ScrollbackLen(), want)
				}
			}
			g.SetScrollbackBase(-30)
			_, _ = g.Write([]byte(strings.Repeat("row\r\n", 50000)))
			check(49967)
			_, _ = g.Write([]byte("\x1b[3J\n\n\x1b[?1049h" + strings.Repeat("\n", 1000)))
			check(49969)
			g.ClearScrollback()
			check(49969)
			_, _ = g.Write([]byte("\x1b[?1049l\n"))
			check(49970)
		})
	}
}

func TestGhosttyMainNumberAfterAltResize(t *testing.T) {
	g := newGhosttyTerminal(20, 4, 12)
	defer g.Close()
	_, _ = g.Write([]byte(strings.Repeat("abcdefghijklmnop\r\n", 4000)))
	_, _ = g.Write([]byte("\x1b[?1049h"))
	g.Resize(10, 5)
	g.Resize(19, 6)
	_, _ = g.Write([]byte("\x1b[?1049l"))
	base, _ := g.ScrollbackBase()
	if n := base + int64(g.ScrollbackLen()+g.CursorPosition().Y); n != 4000 {
		t.Fatalf("main cursor row after two resizes on alternate screen = %d, want 4000", n)
	}
}

func TestGhosttyNumbersAtByteLimit(t *testing.T) {
	g := newGhosttyTerminal(2048, 4, 100)
	defer g.Close()
	_, _ = g.Write([]byte(strings.Repeat("\n", 20000)))
	base, _ := g.ScrollbackBase()
	if n := base + int64(g.ScrollbackLen()); n != 19997 {
		t.Fatalf("history ends at %d, want 19997", n)
	}
}

func TestGhosttySmallerLimitOnAlt(t *testing.T) {
	g := newGhosttyTerminal(80, 4, 200)
	defer g.Close()
	_, _ = g.Write([]byte(strings.Repeat("line\r\n", 300) + "\x1b[?1049h"))
	g.SetScrollbackMaxLines(10)
	_, _ = g.Write([]byte("\x1b[?1049l"))
	base, _ := g.ScrollbackBase()
	if base != 287 || g.ScrollbackLen() != 10 {
		t.Fatalf("base %d, length %d, want 287 and 10", base, g.ScrollbackLen())
	}
}
