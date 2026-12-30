package vt

import (
	"bytes"
	"fmt"
	"maps"
	"math/rand"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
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

func historyImageIDsByCell(e *Emulator) map[uint32]bool {
	ids := map[uint32]bool{}
	e.ScrollbackRows(0, e.ScrollbackLen(), func(_ int, line uv.Line) bool {
		for _, c := range line {
			if id, _, _, ok := ParseSixelMarker(c.Content); ok {
				ids[id] = true
			}
		}
		return true
	})
	return ids
}

// TestNoteScrollbackImageIDsMatchesTheCells scrolls image cells through a
// small history, compressed chunks included, and requires the ids found in
// the packed rows to be the ones found cell by cell.
func TestNoteScrollbackImageIDsMatchesTheCells(t *testing.T) {
	for seed := range int64(40) {
		rng := rand.New(rand.NewSource(seed))
		e := NewEmulator(30, 6)
		e.SetScrollbackMaxLines(1 + rng.Intn(900))
		seen, compressed := 0, 0
		for step := range 1500 {
			switch rng.Intn(6) {
			case 0:
				_, _ = e.WriteString("\x1b[44m")
				e.placeImage(1+rng.Intn(3), 1+rng.Intn(8), uint32(1+rng.Intn(SixelMaxID)), true)
				_, _ = e.WriteString("\x1b[0m")
			case 1:
				_, _ = e.WriteString("\x1b]8;;http://x.y/" + SixelMarkerLead + "\x1b\\link\x1b]8;;\x1b\\ e\xcc\x81" + SixelMarkerLead)
			default:
				_, _ = e.WriteString("text\r\n\r\n")
			}
			if step%100 != 0 {
				continue
			}
			got, want := map[uint32]bool{}, historyImageIDsByCell(e)
			e.NoteScrollbackImageIDs(got)
			if !maps.Equal(got, want) {
				t.Fatalf("seed %d step %d: ids %v, want %v", seed, step, got, want)
			}
			seen += len(want)
			for i := range e.scrs[0].scrollback.chunks {
				if e.scrs[0].scrollback.chunks[i].compressed {
					compressed++
				}
			}
		}
		if seed == 0 && (seen == 0 || compressed == 0) {
			t.Fatalf("%d ids seen, %d compressed chunks", seen, compressed)
		}
	}
}

func BenchmarkHistoryImageIDs(b *testing.B) {
	e := NewEmulator(150, 40)
	e.SetScrollbackMaxLines(10000)
	e.placeImage(3, 10, 7, true)
	for i := range 9000 {
		_, _ = fmt.Fprintf(e, "line %d src/internal/session/file_%d.go:42: compiled package ok\r\n", i, i)
	}
	b.Run("cells", func(b *testing.B) {
		for b.Loop() {
			historyImageIDsByCell(e)
		}
	})
	b.Run("text", func(b *testing.B) {
		lead := []byte(SixelMarkerLead)
		for b.Loop() {
			e.ScrollbackText(0, e.ScrollbackLen(), func(_, _ int, cells []TextCell) bool {
				for _, c := range cells {
					_ = bytes.HasPrefix(c.Content, lead)
				}
				return true
			})
		}
	})
	b.Run("packed", func(b *testing.B) {
		for b.Loop() {
			e.NoteScrollbackImageIDs(map[uint32]bool{})
		}
	})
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
