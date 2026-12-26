package vt_test

import (
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

type cellReader interface {
	CellAt(x, y int) *uv.Cell
	CellInto(x, y int, dst *uv.Cell) bool
	MainCellInto(x, y int, dst *uv.Cell) bool
	FillsEveryRow(w, h int) bool
}

// TestCellIntoReadsWhatCellAtReads checks, on the engine of this build, that
// the reads that copy a cell give the cell that CellAt gives, and that they
// allocate nothing. A renderer reads each cell of a frame this way, so one
// allocation here is one for each cell of the screen.
func TestCellIntoReadsWhatCellAtReads(t *testing.T) {
	const w, h = 40, 6
	e := vt.New(w, h)
	defer func() { _ = e.Close() }()
	if _, err := e.Write([]byte("plain\r\n\x1b[1;31mstyled red\x1b[0m\r\n\x1b[48;2;10;20;30mwide 界中\x1b[0m\r\ncombining e\xcc\x81")); err != nil {
		t.Fatal(err)
	}
	r, ok := e.(cellReader)
	if !ok {
		t.Fatalf("%T has no reads that copy a cell", e)
	}
	var got uv.Cell
	for y := range h {
		for x := range w {
			want := r.CellAt(x, y)
			if !r.CellInto(x, y, &got) || !got.Equal(want) {
				t.Fatalf("CellInto at %d,%d gives %+v, want %+v", x, y, got, *want)
			}
			if !r.MainCellInto(x, y, &got) || !got.Equal(want) {
				t.Fatalf("MainCellInto at %d,%d gives %+v, want %+v", x, y, got, *want)
			}
		}
	}
	if r.CellInto(w, 0, &got) || r.CellInto(0, h, &got) {
		t.Fatal("CellInto reports a cell outside the screen")
	}
	if !r.FillsEveryRow(w, h) || r.FillsEveryRow(w+1, h) {
		t.Fatal("FillsEveryRow does not hold for the width of the screen alone")
	}
	if n := testing.AllocsPerRun(20, func() {
		for y := range h {
			for x := range w {
				r.CellInto(x, y, &got)
			}
		}
		r.FillsEveryRow(w, h)
	}); n != 0 {
		t.Fatalf("one read of the screen makes %.0f allocations, want 0", n)
	}
}
