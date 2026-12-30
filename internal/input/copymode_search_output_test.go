package input

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestCopyModeAgainstNumberedRows(t *testing.T) {
	for seed := uint64(1); seed <= 16; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			rng := rand.New(rand.NewPCG(seed, 7))
			o, w := entryOS(t, "")
			if _, ok := w.Terminal.ScrollbackBase(); !ok {
				t.Skip("history has no row numbers")
			}
			const capacity = 64
			w.SetScrollbackMaxLines(capacity)
			var rows []string
			appendRows := func(n int) {
				t.Helper()
				var b strings.Builder
				for range n {
					i := len(rows)
					label := "row"
					if i%7 == 0 {
						label = "hit"
					}
					rows = append(rows, fmt.Sprintf("%s %04d", label, i))
					b.WriteString("\r\n" + rows[i])
				}
				w.WriteOutput([]byte(b.String()))
				w.ApplyScrollAnchor()
			}
			appendRows(130)
			w.EnterCopyMode()
			keys := func(k ...string) {
				typeCopyKeys(o, w, k...)
				w.RecordScrollAnchor()
			}
			keys("G")
			cursor := len(rows) - 1
			mark, start, searched := -1, -1, 0
			first := func() int { return len(rows) - capacity - w.ContentHeight() }
			var trace []string
			commands := []string{"k", "j", "print", "V", "gg", "G", "ma", "'a", "/ print esc", "/hit", "n"}
			for step := range 120 {
				op := rng.IntN(11)
				if start >= 0 {
					op = rng.IntN(4)
				}
				trace = append(trace, commands[op])
				switch op {
				case 0:
					keys("k")
					cursor = max(first(), cursor-1)
				case 1:
					keys("j")
					cursor = min(len(rows)-1, cursor+1)
				case 2:
					n := 1 + rng.IntN(13)
					follow := start < 0 && cursor >= len(rows)-w.ContentHeight()
					if follow {
						keys("G")
						cursor = len(rows) - 1
					}
					trace[len(trace)-1] = fmt.Sprintf("+%d", n)
					appendRows(n)
					if follow {
						cursor += n
					}
					if min(cursor, start) < first() {
						start = -1
					}
					cursor = max(cursor, first())
				case 3:
					if start < 0 {
						keys("V")
						start = cursor
					} else {
						keys("esc")
						start = -1
					}
				case 4:
					keys("gg")
					cursor = first()
				case 5:
					keys("G")
					cursor = len(rows) - 1
				case 6:
					keys("ma")
					mark = cursor
				case 7:
					keys("'a")
					if mark >= first() {
						cursor = mark
					}
				case 8:
					keys("/")
					appendRows(1 + rng.IntN(12))
					keys("esc")
					cursor = max(cursor, first())
					searched = 0
				case 9, 10:
					if op == 9 {
						keys("/", "hit", "enter")
						searched = len(rows)
					} else {
						keys("n")
					}
					for k := 1; k <= len(rows); k++ {
						i := (cursor + k) % len(rows)
						if i >= first() && i < searched && strings.HasPrefix(rows[i], "hit") {
							cursor = i
							break
						}
					}
				}
				if got := cursorLine(t, w); got != rows[cursor] {
					t.Fatalf("step %d %v: on %q, want %q", step, trace, got, rows[cursor])
				}
				want := ""
				if start >= 0 {
					want = strings.Join(rows[min(start, cursor):max(start, cursor)+1], "\n")
				}
				if got, read := windowSelection(w); got != want || read != nil {
					t.Fatalf("step %d %v: selected %q, want %q", step, trace, got, want)
				}
			}
		})
	}
}
