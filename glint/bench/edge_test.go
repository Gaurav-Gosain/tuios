//go:build crayon

package bench

import (
	"slices"
	"strings"
	"testing"

	"samouly.fun/crayon"
	"tuios.dev/glint"
)

func TestLineLimits(t *testing.T) {
	g := glint.ByName("go")
	for _, n := range []int{65536, 1 << 20, glint.MaxLine, glint.MaxLine + 1} {
		line := "/*" + strings.Repeat("x", n-4) + "*/"
		st, toks := g.Line(glint.State{}, line, nil)
		_, next := g.Line(st, "return", nil)
		c := crayon.NewScanner(crayon.Lookup("go"))
		spans := c.ScanLine(nil, line)
		follow := c.ScanLine(nil, "return")
		gEnd, cEnd := toks[len(toks)-1].End(), int(spans[len(spans)-1].End)
		gKeyword := len(next) > 0 && next[0].Class() == glint.Keyword
		cKeyword := len(follow) > 0 && follow[0].Class == crayon.Keyword
		t.Logf("%d bytes. Glint ends at %d. Crayon ends at %d. Next keyword %t/%t.", n, gEnd, cEnd, gKeyword, cKeyword)
		if gEnd != min(n, glint.MaxLine) || cEnd != n || !cKeyword || (n <= glint.MaxLine && !gKeyword) {
			t.Errorf("Check the comment boundary at %d bytes.", n)
		}
	}
}

func TestResume(t *testing.T) {
	files := loadFiles(t)
	if len(files) == 0 {
		t.Skip("Run fetch.sh to get the corpus.")
	}
	for _, f := range files {
		g := glint.Detect(f.path, f.lines[0])
		c := crayon.NewScanner(crayon.Detect(f.path, f.lines[0]))
		if g == 0 || c == nil {
			t.Fatal(f.path)
		}
		var st glint.State
		degraded := 0
		for i, line := range append(f.lines, "\xff\x00/*", "\\\"", "*/", "\xf0\x9f") {
			cursor := c.Cursor()
			next, tokens := g.Line(st, line, nil)
			spans := c.ScanLine(nil, line)
			after := c.Cursor()
			half := line[:len(line)/2]
			g.Line(st, half, nil)
			repeat, again := g.Line(st, line, nil)
			c.SetCursor(cursor)
			c.ScanLine(nil, half)
			c.SetCursor(cursor)
			replay := c.ScanLine(nil, line)
			if after.Degraded() {
				degraded++
			} else if !after.Equal(c.Cursor()) {
				t.Fatalf("The cursor differs at %s line %d.", f.path, i+1)
			}
			if repeat != next || !slices.Equal(tokens, again) || !slices.Equal(spans, replay) {
				t.Fatalf("The replay differs at %s line %d.", f.path, i+1)
			}
			end := 0
			for _, tok := range tokens {
				if tok.End() <= end {
					t.Fatal(f.path)
				}
				end = tok.End()
			}
			if end != len(line) {
				t.Fatal(f.path)
			}
			end = 0
			for _, span := range spans {
				if int(span.Start) < end || span.End <= span.Start || int(span.End) > len(line) {
					t.Fatal(f.path, i, span)
				}
				end = int(span.End)
			}
			st = next
		}
		if degraded > 0 {
			t.Logf("%s has %d degraded cursors.", f.path, degraded)
		}
	}
}
