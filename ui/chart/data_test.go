package chart

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func text(f *ui.Frame, y, x0, x1 int) string {
	s := ""
	for x := x0; x < x1; x++ {
		c := f.Buf.At(x, y)
		if c.Rune != 0 {
			s += string(rune(c.Rune))
		}
	}
	return s
}

func big() *ui.Frame {
	f := ui.NewFrame(40, 12, token.MustDerive(seeds).Fit(token.TrueColor))
	f.Begin(time.Time{})
	return f
}

func TestTile(t *testing.T) {
	f := big()
	tile := Tile{Label: "Requests", Unit: "req/s", Value: "1,553", Delta: "9.7%", Up: true, Tone: ui.Success}
	tile.Draw(f, cell.Rect{X: 0, Y: 0, W: 30, H: TileHeight})
	if got := text(f, 1, 2, 16); got != "Requests req/s" {
		t.Errorf("label row = %q", got)
	}
	if got := text(f, 1, 22, 28); got != "▲ 9.7%" {
		t.Errorf("change = %q", got)
	}
	if c := f.Buf.At(2, 3); c.Rune == ' ' || c.Rune == 0 {
		t.Error("no big digit under the label")
	}
	f = big()
	tile.Draw(f, cell.Rect{X: 0, Y: 0, W: 16, H: TileHeight})
	if got := text(f, 2, 2, 7); got != "1,553" {
		t.Errorf("narrow tile value = %q, want plain text", got)
	}
}

func TestReadout(t *testing.T) {
	f := big()
	rows := []ReadoutRow{{Role: plot.Series1, Label: "Requests", Value: "1,496"}, {Label: "Hit rate", Value: "73.9%", Bold: true}}
	w, h := ReadoutSize("14:33:09", rows)
	if w != 4+2+8+3+5 || h != 3 {
		t.Fatalf("size = %dx%d", w, h)
	}
	Readout(f, cell.Rect{X: 1, Y: 1, W: w, H: h}, "14:33:09", rows)
	if got := text(f, 2, 3, 3+w-4); got != "● Requests   1,496" {
		t.Errorf("row = %q", got)
	}
}

func TestDataNoAlloc(t *testing.T) {
	f := big()
	tile := Tile{Label: "Requests", Unit: "req/s", Value: "1,553", Delta: "9.7%", Up: true, Tone: ui.Success}
	rows := []ReadoutRow{{Role: plot.Series1, Label: "Requests", Value: "1,496"}, {Label: "Hit rate", Value: "73.9%", Bold: true}}
	draw := func() {
		tile.Draw(f, cell.Rect{X: 0, Y: 0, W: 30, H: TileHeight})
		Readout(f, cell.Rect{X: 1, Y: 8, W: 22, H: 3}, "14:33:09", rows)
	}
	draw()
	if n := testing.AllocsPerRun(50, draw); n != 0 {
		t.Errorf("a warm tile and readout allocate %v times", n)
	}
}
