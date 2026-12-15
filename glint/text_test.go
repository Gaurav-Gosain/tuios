package glint

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTextParallel checks that the parallel scan gives the same tokens and
// states as the serial one on the GLINT_BENCH files, repeated to be large.
func TestTextParallel(t *testing.T) {
	glob := os.Getenv("GLINT_BENCH")
	if glob == "" {
		t.Skip("GLINT_BENCH not set")
	}
	l, text := benchText(glob)
	text = strings.Repeat(text, 8)
	var a, c Doc
	sa := l.Text(State{}, text, &a)
	mono := func(d *Doc, name string) {
		for i := 1; i < len(d.Lines); i++ {
			if d.Lines[i] < d.Lines[i-1] {
				t.Fatalf("%s: Lines[%d]=%d < Lines[%d]=%d of %d", name, i, d.Lines[i], i-1, d.Lines[i-1], len(d.Lines))
			}
		}
	}
	mono(&a, "serial")
	for _, w := range []int{2, 4, 8} {
		sc, redo := l.TextParallel(State{}, text, &c, w)
		mono(&c, "parallel")
		if sa != sc || len(a.Lines) != len(c.Lines) {
			t.Fatalf("workers %d: end state or line count differs", w)
		}
		for i := 0; i+1 < len(a.Lines); i++ {
			x, y := a.Line(i), c.Line(i)
			if len(x) != len(y) || a.States[i] != c.States[i] {
				t.Fatalf("workers %d: line %d differs", w, i)
			}
			for k := range x {
				if x[k] != y[k] {
					t.Fatalf("workers %d: line %d token %d differs", w, i, k)
				}
			}
		}
		t.Logf("workers %d: %d lines, %d rescanned", w, len(a.Lines)-1, redo)
	}
}

// benchText joins the GLINT_BENCH files into one text.
func benchText(glob string) (Lang, string) {
	paths, _ := filepath.Glob(glob)
	var b strings.Builder
	var l Lang
	for _, p := range paths {
		if strings.HasSuffix(p, ".ref") {
			continue
		}
		data, _ := os.ReadFile(p)
		if l == 0 {
			l = Detect(p, "")
		}
		b.Write(data)
		if !strings.HasSuffix(string(data), "\n") {
			b.WriteByte('\n')
		}
	}
	return l, b.String()
}

// firstLines returns the first n lines of text, repeating it as needed.
func firstLines(text string, n int) string {
	var b strings.Builder
	for k := 0; k < n; {
		for i := 0; i < len(text) && k < n; k++ {
			j := strings.IndexByte(text[i:], '\n')
			b.WriteString(text[i : i+j+1])
			i += j + 1
		}
	}
	return b.String()
}

// TestTextWall prints the wall time of a whole-text scan for 1k, 10k and
// 100k lines on 1, 4 and 8 workers, with the lines each one rescans.
func TestTextWall(t *testing.T) {
	glob := os.Getenv("GLINT_BENCH")
	if glob == "" || os.Getenv("GLINT_WALL") == "" {
		t.Skip("GLINT_BENCH or GLINT_WALL not set")
	}
	l, base := benchText(glob)
	var d Doc
	for _, n := range []int{1000, 10000, 100000} {
		text := firstLines(base, n)
		row := fmt.Sprintf("%v %d", int(l), n)
		for _, w := range []int{1, 4, 8} {
			best, redo := time.Duration(1<<62), 0
			for r := 0; r < 7; r++ {
				t0 := time.Now()
				if w == 1 {
					l.Text(State{}, text, &d)
				} else {
					_, redo = l.TextParallel(State{}, text, &d, w)
				}
				best = min(best, time.Since(t0))
			}
			row += fmt.Sprintf(" w%d=%.0fus/%d", w, float64(best.Nanoseconds())/1e3, redo)
		}
		t.Log(row)
	}
}
