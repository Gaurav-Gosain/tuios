package vt

import (
	"fmt"
	"maps"
	"math/rand"
	"testing"
)

func imageIDsByCell(e *Emulator) map[uint32]bool {
	ids := map[uint32]bool{}
	for y := range e.Height() {
		for x := range e.Width() {
			if c := e.CellAt(x, y); c != nil {
				if id, _, _, ok := ParseSixelMarker(c.Content); ok {
					ids[id] = true
				}
			}
			if !e.IsAltScreen() {
				continue
			}
			if c := e.MainCellAt(x, y); c != nil {
				if id, _, _, ok := ParseSixelMarker(c.Content); ok {
					ids[id] = true
				}
			}
		}
	}
	return ids
}

// TestNoteImageIDsMatchesTheCells draws, overwrites, scrolls and resizes image
// cells on both screens and requires the ids found in the grid to be the ones
// found cell by cell.
func TestNoteImageIDsMatchesTheCells(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	e := NewEmulator(40, 12)
	seen := 0
	for step := range 4000 {
		_, _ = fmt.Fprintf(e, "\x1b[%d;%dH", 1+rng.Intn(12), 1+rng.Intn(40))
		switch rng.Intn(9) {
		case 0, 1, 2:
			e.placeImage(1+rng.Intn(4), 1+rng.Intn(8), uint32(1+rng.Intn(400)), rng.Intn(2) == 0)
		case 3:
			_, _ = e.WriteString("text e\xcc\x81 \xf0\x9f\x91\x8d")
		case 4:
			_, _ = e.WriteString("\x1b[2K")
		case 5:
			_, _ = e.WriteString("\r\n\n\n")
		case 6:
			_, _ = e.WriteString([]string{"\x1b[?1049h", "\x1b[?1049l"}[rng.Intn(2)])
		case 7:
			_, _ = e.WriteString([]string{"\x1b[2L", "\x1b[2M", "\x1b[3@", "\x1b[3P", "\x1b[2J"}[rng.Intn(5)])
		case 8:
			e.Resize(20+rng.Intn(40), 5+rng.Intn(15))
		}
		got, want := map[uint32]bool{}, imageIDsByCell(e)
		e.NoteImageIDs(got)
		if !maps.Equal(got, want) {
			t.Fatalf("step %d: ids %v, want %v", step, got, want)
		}
		seen += len(want)
	}
	if seen == 0 {
		t.Fatal("no image was ever on the screen")
	}
}
