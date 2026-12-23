package vt

import (
	"bytes"
	"fmt"
	"image/color"
	"math/rand"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func randomHistoryCell(rng *rand.Rand) *uv.Cell {
	c := &uv.Cell{Content: string(rune('a' + rng.Intn(26))), Width: 1}
	switch rng.Intn(10) {
	case 0:
		c.Content, c.Width = "漢", 2
	case 1:
		c.Content, c.Width = "\U0001F468\u200d\U0001F469\u200d\U0001F467", 2
	case 2:
		c.Content = "e\u0301"
	case 3:
		c.Content = "\xff"
	case 4:
		c.Content, c.Width = "", 0
	case 5:
		c.Content = " "
	case 6:
		c.Content = "é"
	}
	switch rng.Intn(8) {
	case 0:
		c.Style.Fg = ansi.BasicColor(rng.Intn(16))
	case 1:
		c.Style.Bg = ansi.IndexedColor(rng.Intn(256))
	case 2:
		c.Style.Fg = ansi.RGBColor{R: uint8(rng.Intn(256)), G: 3, B: 9}
	case 3:
		c.Style.UnderlineColor = color.NRGBA{R: uint8(rng.Intn(4)), A: 0x80}
		c.Style.Underline = uv.UnderlineCurly
	case 4:
		c.Style.Attrs = uint8(1 + rng.Intn(8))
	case 5:
		c.Link = uv.Link{URL: fmt.Sprintf("https://example.com/%d", rng.Intn(3)), Params: "id=1"}
	case 6:
		c.Style.Bg = color.RGBA{R: 1, G: 2, B: 3, A: 0x40}
	}
	return c
}

// TestEncodeCellsMatchesEncodeLine holds the history encode of compact cells
// to the bytes encodeLine writes for the same cells decoded, on random rows of
// every kind of cell the grid stores, and on plain rows through the byte copy.
func TestEncodeCellsMatchesEncodeLine(t *testing.T) {
	for seed := range int64(2000) {
		rng := rand.New(rand.NewSource(seed))
		w := 1 + rng.Intn(60)
		g := newGrid(w, 1)
		if rng.Intn(4) == 0 {
			g.makeLive(0)
			g.blankRows(0, 1, nil)
			run := make([]byte, 1+rng.Intn(w))
			for i := range run {
				run[i] = byte(' ' + rng.Intn(95))
			}
			g.printASCII(0, 0, run, &uv.Cell{Width: 1})
			if !g.rows[0].plain {
				t.Fatalf("seed %d: a blank row with an ASCII run in the default pen is not plain", seed)
			}
		} else {
			for range 1 + rng.Intn(3*w) {
				g.SetCell(rng.Intn(w), 0, randomHistoryCell(rng))
			}
		}
		if !g.rows[0].live {
			continue
		}
		cells := g.rows[0].cells[:g.textExtent(0)]
		line := make(uv.Line, len(cells))
		g.decodeInto(line, cells)
		want := NewScrollback(4).encodeLine(nil, line, w)

		if got := NewScrollback(4).encodeCells(nil, cells, &g.tab, w); !bytes.Equal(got, want) {
			t.Fatalf("seed %d: encodeCells wrote\n%q\nencodeLine wrote\n%q", seed, got, want)
		}
		sb := NewScrollback(4)
		sb.pushCells(cells, g.rows[0].plain, &g.tab, w, 0)
		if got := sb.lineBytes(0); !bytes.Equal(got, want) {
			t.Fatalf("seed %d (plain %v): pushCells stored\n%q\nencodeLine wrote\n%q", seed, g.rows[0].plain, got, want)
		}
	}
}
