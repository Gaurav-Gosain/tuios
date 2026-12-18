package vt

import (
	"fmt"
	"math/rand"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	kcell "tuios.dev/cell"
)

func refCell(tab *kcell.Table, c *uv.Cell) kcell.Cell {
	if c.Width == 0 && c.Content == "" {
		return kcell.Cell{Style: CellStyle(tab, &c.Style, &c.Link)}
	}
	st := CellStyle(tab, &c.Style, &c.Link)
	content := c.Content
	if content == "" {
		content = " "
	}
	return tab.TextCell(content, max(c.Width, 1), st)
}

var rowIntoPieces = []string{
	"abc", "x", "\xe4\xb8\x96", "e\xcc\x81", "\xf0\x9f\x91\x8d\xf0\x9f\x8f\xbd", "\xf0\x9f\x87\xaf\xf0\x9f\x87\xb5",
	"\r\n", "\x1b[31m", "\x1b[m", "\x1b[1;3;4m", "\x1b[4:3m", "\x1b[58;5;99m", "\x1b[38;5;200m",
	"\x1b[48;2;10;20;30m", "\x1b[7m", "\x1b]8;id=k;https://example.com\x07", "\x1b]8;;\x07",
	"\x1b[2K", "\x1b[3@", "\x1b[2P", "\x1b[4X", "\x1b[S", "\x1b[L", "\t", "\x08", "\x1b[2;3H",
}

// TestRowIntoMatchesRowCells checks that RowInto writes the cells the uv row
// of RowCells converts to, across colours, links, wide text and clusters, and
// across resets of the cell table.
func TestRowIntoMatchesRowCells(t *testing.T) {
	for seed := range int64(6) {
		rng := rand.New(rand.NewSource(seed))
		e := NewEmulator(11, 5)
		tab := kcell.NewTable()
		var m RowMap
		dst := make([]kcell.Cell, 11)
		for step := range 300 {
			if step%97 == 0 {
				tab.Reset()
			}
			if step%41 == 0 {
				_, _ = fmt.Fprintf(e, "\x1b[38;2;%d;%d;%dm", rng.Intn(256), rng.Intn(256), rng.Intn(256))
			}
			_, _ = e.Write([]byte(rowIntoPieces[rng.Intn(len(rowIntoPieces))]))
			for y := range 5 {
				row := e.RowCells(y)
				got := e.RowInto(dst, y, tab, &m)
				if got != (row != nil) {
					t.Fatalf("seed %d step %d row %d: RowInto %v, RowCells nil %v", seed, step, y, got, row == nil)
				}
				if !got {
					continue
				}
				for x := range dst {
					if want := refCell(tab, &row[x]); dst[x] != want {
						t.Fatalf("seed %d step %d cell %d,%d: RowInto %+v, want %+v (%+v)", seed, step, x, y, dst[x], want, row[x])
					}
				}
			}
		}
	}
}
