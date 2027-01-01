package vt

import (
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestPendingWrapUsesOnlyValidCells(t *testing.T) {
	e := NewEmulator(6, 2)
	defer e.Close()
	_, _ = e.WriteString("\x1b[44mabcd界")
	for _, p := range []struct{ x, y, want int }{{5, 0, 4}, {5, 1, 5}, {6, 0, 6}, {5, 2, 5}} {
		e.scr.cur.X, e.scr.cur.Y = p.x, p.y
		e.RestoreCursorPendingWrap(true)
		if e.parkedX != p.want || e.parkedY != p.y {
			t.Errorf("cursor (%d,%d) parked at (%d,%d), want (%d,%d)", p.x, p.y, e.parkedX, e.parkedY, p.want, p.y)
		}
	}
}

func TestImageMarkersKeepBackgroundWithoutMirrors(t *testing.T) {
	e := NewEmulator(12, 4)
	defer e.Close()
	_, _ = e.WriteString("\x1b[48;2;11;22;33mabcdefghijkl\x1b[2;1Habcdefghij\x1b[0m\x1b[1;2H")
	var start uv.Cell
	e.CellInto(1, 0, &start)
	if start.Style.Bg == nil {
		t.Fatal("missing initial background")
	}
	e.PlaceImageMarkers(2, 2, 7, false)
	e.RestoreCursorPosition(4, 0)
	e.ReserveKittyPlacement(&KittyCommand{Action: KittyActionPlace, Columns: 2, Rows: 2})
	check := func(x, y int, id uint32, image bool) {
		t.Helper()
		var c uv.Cell
		e.CellInto(x, y, &c)
		got, _, _, ok := ParseSixelMarker(c.Content)
		if ok != image || image && got != id || !image && c.Content != " " || c.Style.Bg != start.Style.Bg {
			t.Errorf("cell (%d,%d) = %#v, want image %t with id %d and original background", x, y, c, image, id)
		}
	}
	check(1, 0, 7, true)
	check(5, 1, 0, true)
	e.EraseImageMarkers(func(id uint32) bool { return id == 7 })
	check(1, 0, 0, false)
	check(5, 1, 0, true)
	for y, row := range e.scr.buf.rows {
		if row.mirror != nil {
			t.Errorf("image operation copied row %d", y)
		}
	}
}
