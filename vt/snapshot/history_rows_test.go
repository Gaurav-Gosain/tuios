package snapshot

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/vt"
)

type heldLine struct {
	number          int64
	line            uv.Line
	wrapped, padded bool
}

func pageLines(t *testing.T, term vt.Terminal, p *HistoryPage) ([]heldLine, error) {
	t.Helper()
	var held []heldLine
	err := p.Lines(term, func(number int64, line uv.Line, wrapped, padded bool) {
		held = append(held, heldLine{number, line, wrapped, padded})
	})
	return held, err
}

// TestHistoryRowsGiveTheLinesOfThePage reads random pages both ways, whole
// and cut short, and compares every line, number, flag and error.
func TestHistoryRowsGiveTheLinesOfThePage(t *testing.T) {
	rng := rand.New(rand.NewPCG(41, 42))
	lines, damaged := 0, 0
	for round := range 200 {
		w, h := 4+rng.IntN(40), 2+rng.IntN(6)
		src := vt.NewWithScrollback(w, h, 400)
		for range 1 + rng.IntN(5) {
			_, _ = src.Write([]byte(randomPaneText(rng, false)))
		}
		page, finish := CaptureHistoryRange(src, 0, src.ScrollbackLen())
		finish()
		if rng.IntN(3) == 0 && len(page.Packed) > 2 {
			page.Packed = page.Packed[:rng.IntN(len(page.Packed))]
		}
		want, wantErr := pageLines(t, src, page)
		rows, err := page.Rows(src)
		if fmt.Sprint(err) != fmt.Sprint(wantErr) {
			t.Fatalf("round %d: error %v, want %v", round, err, wantErr)
		}
		if err != nil {
			damaged++
		}
		if rows.Len() != len(want) {
			t.Fatalf("round %d: %d lines, want %d", round, rows.Len(), len(want))
		}
		var shared RowBuffer
		for _, i := range rng.Perm(len(want)) {
			wrapped, padded := rows.Flags(i)
			got := heldLine{rows.First() + int64(i), rows.Read(i, &shared), wrapped, padded}
			if got.line == nil || !reflect.DeepEqual(got, want[i]) {
				t.Fatalf("round %d line %d:\n%v\nwant\n%v", round, i, got, want[i])
			}
			lines++
		}
	}
	if lines < 5000 || damaged < 20 {
		t.Fatalf("only %d lines and %d damaged pages were compared", lines, damaged)
	}
}

type searchHit struct {
	line, startCol, endCol int
}

func TestHistoryRowsSearchMatchesLineMatcher(t *testing.T) {
	rng := rand.New(rand.NewPCG(91, 92))
	queries := []struct {
		q    string
		sens bool
	}{
		{"a", false},
		{"A", true},
		{"  ", false},
		{"row", false},
		{"ROW", true},
		{"row 5", false},
		{"日本語", false},
		{"日", true},
		{"é", false},
		{"É", true},
		{"σ", false},
		{"Σ", false},
		{"😀", false},
		{"x   ", false},
		{"x  ", false},
		{" 59", false},
		{"59 ", false},
		{"   ", false},
		{"not-present-xyz", false},
	}
	var corpus = []string{
		"plain ASCII row 59 with trailing spaces   \r\n",
		"\x1b[31mRed\x1b[32mGreen\x1b[34mBlue\x1b[0m ROW 590\r\n",
		"wide 日本語 mixed with row 5 and emoji 😀 end\r\n",
		"greek Σ σ ς and accented É é café\r\n",
		"short x\r\n",
		"   leading and trailing   \r\n",
		"sixel " + vt.SixelMarkerLead + "0001 after\r\n",
	}
	totalHits := 0
	for round := range 40 {
		w, h := 12+rng.IntN(50), 3+rng.IntN(5)
		src := vt.NewWithScrollback(w, h, 400)
		for _, s := range corpus {
			_, _ = src.Write([]byte(s))
		}
		for range 3 + rng.IntN(5) {
			_, _ = src.Write([]byte(randomPaneText(rng, false)))
		}
		page, finish := CaptureHistoryRange(src, 0, src.ScrollbackLen())
		finish()
		rows, err := page.Rows(src)
		if err != nil {
			t.Fatalf("round %d: Rows: %v", round, err)
		}
		from := rng.IntN(max(rows.Len()/3, 1))
		end := rows.Len() - rng.IntN(max(rows.Len()/3, 1))
		if end < from {
			end = from
		}
		base := 17
		for _, qc := range queries {
			var want []searchHit
			m := vt.NewLineMatcher(qc.q, qc.sens)
			var buf RowBuffer
			var line uv.Line
			cell := func(x int) *uv.Cell { return &line[x] }
			for i := from; i < end; i++ {
				line = rows.Read(i, &buf)
				m.Match(base+i, len(line), len(line), cell, func(l, s, e int) bool {
					want = append(want, searchHit{l, s, e})
					return true
				})
			}
			var got []searchHit
			s := NewHistorySearcher(qc.q, qc.sens)
			s.Search(rows, from, end, base, func(l, s, e int) bool {
				got = append(got, searchHit{l, s, e})
				return true
			})
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("round %d query %q (sens=%v) [%d,%d): got %v, want %v", round, qc.q, qc.sens, from, end, got, want)
			}
			totalHits += len(got)
			if len(want) >= 2 {
				limit := len(want) / 2
				var partial []searchHit
				stopped := !s.Search(rows, from, end, base, func(l, s, e int) bool {
					partial = append(partial, searchHit{l, s, e})
					return len(partial) < limit
				})
				if !stopped || !reflect.DeepEqual(partial, want[:limit]) {
					t.Fatalf("round %d query %q early stop: stopped=%v got %v want %v", round, qc.q, stopped, partial, want[:limit])
				}
			}
		}
	}
	if totalHits < 500 {
		t.Fatalf("too few search hits verified: %d", totalHits)
	}
}

func TestHistorySearcherExactCaseSplitUTF8Bytes(t *testing.T) {
	src := vt.NewWithScrollback(20, 2, 100)
	_, _ = src.Write([]byte("éab\r\n\r\n\r\n"))
	page, finish := CaptureHistoryRange(src, 0, src.ScrollbackLen())
	finish()
	rows, err := page.Rows(src)
	if err != nil {
		t.Fatalf("Rows: %v", err)
	}
	query := string([]byte{0xa9, 0x61, 0x62})
	var got []searchHit
	s := NewHistorySearcher(query, true)
	s.Search(rows, 0, rows.Len(), 0, func(l, sc, ec int) bool {
		got = append(got, searchHit{l, sc, ec})
		return true
	})
	want := []searchHit{{0, 0, 3}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
