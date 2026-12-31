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
