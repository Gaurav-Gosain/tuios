package vt

import (
	"math/rand"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

type stampedTerminal interface {
	Write(p []byte) (int, error)
	Resize(width, height int)
	Width() int
	Height() int
	CellAt(x, y int) *uv.Cell
	RowStamp(y int) RowStamp
	RowCells(y int) uv.Line
}

func rowSnapshot(e stampedTerminal, y int) []uv.Cell {
	out := make([]uv.Cell, e.Width())
	for x := range out {
		out[x] = *e.CellAt(x, y)
	}
	return out
}

func sameRow(a, b []uv.Cell) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Equal(&b[i]) {
			return false
		}
	}
	return true
}

func checkStamps(t *testing.T, name string, e stampedTerminal, before []RowStamp, rows [][]uv.Cell) {
	t.Helper()
	for y := range min(len(before), e.Height()) {
		if !sameRow(rows[y], rowSnapshot(e, y)) && e.RowStamp(y) == before[y] {
			t.Fatalf("%s: row %d changed but kept its stamp", name, y)
		}
	}
}

func snapshotAll(e stampedTerminal) ([]RowStamp, [][]uv.Cell) {
	stamps := make([]RowStamp, e.Height())
	rows := make([][]uv.Cell, e.Height())
	for y := range stamps {
		stamps[y], rows[y] = e.RowStamp(y), rowSnapshot(e, y)
	}
	return stamps, rows
}

// TestRowStampTracksEveryChange drives each kind of write and checks the
// contract a renderer relies on: a row whose cells changed reads a new stamp,
// and a row nothing touched keeps its stamp.
func TestRowStampTracksEveryChange(t *testing.T) {
	type step struct {
		name  string
		input string
		kept  []int
	}
	steps := []step{
		{"print on row 2", "\x1b[3;1Hhello", []int{0, 1, 3, 4}},
		{"print one ASCII cell", "\x1b[3;2HX", []int{0, 1, 3, 4}},
		{"wide character", "\x1b[4;1H\xe4\xb8\x96", []int{0, 1, 2, 4}},
		{"styled cell", "\x1b[1;1H\x1b[31mR\x1b[m", []int{1, 2, 3, 4}},
		{"erase line", "\x1b[3;1H\x1b[2K", []int{0, 1, 3, 4}},
		{"erase chars", "\x1b[1;1H\x1b[1X", []int{1, 2, 3, 4}},
		{"insert line", "\x1b[2;1H\x1b[L", nil},
		{"delete line", "\x1b[2;1H\x1b[M", nil},
		{"insert chars", "\x1b[1;1H\x1b[2@", []int{1, 2, 3, 4}},
		{"delete chars", "\x1b[1;1H\x1b[2P", []int{1, 2, 3, 4}},
		{"scroll up", "\x1b[5;1H\n", nil},
		{"erase display", "\x1b[2J", nil},
		{"alternate screen", "\x1b[?1049h", nil},
		{"back to main", "\x1b[?1049l", nil},
	}
	e := NewEmulator(10, 5)
	_, _ = e.Write([]byte("row0\r\nrow1\r\nrow2\r\nrow3\r\nrow4"))
	for _, s := range steps {
		before, rows := snapshotAll(e)
		_, _ = e.Write([]byte(s.input))
		checkStamps(t, s.name, e, before, rows)
		for _, y := range s.kept {
			if e.RowStamp(y) != before[y] {
				t.Errorf("%s: row %d did not change but has a new stamp", s.name, y)
			}
		}
	}

	before := e.RowStamp(0)
	e.Resize(12, 5)
	if e.RowStamp(0) == before {
		t.Error("resize: row 0 kept its stamp")
	}
}

// TestRowCellsMatchCellAt checks that RowCells hands out the cells CellAt
// does, and nil for a row nothing printed on.
func TestRowCellsMatchCellAt(t *testing.T) {
	e := NewEmulator(8, 3)
	_, _ = e.Write([]byte("\x1b[32mab\x1b[m\xe4\xb8\x96"))
	row := e.RowCells(0)
	if len(row) != 8 {
		t.Fatalf("row 0 has %d cells, want 8", len(row))
	}
	for x := range row {
		if c := e.CellAt(x, 0); !c.Equal(&row[x]) {
			t.Errorf("cell %d: RowCells %+v, CellAt %+v", x, row[x], *c)
		}
	}
	if e.RowCells(2) != nil {
		t.Error("row 2 holds nothing but RowCells returned cells")
	}
}

// TestRowStampRandomWrites feeds random escape sequences and text and checks
// after each one that no row changed under an unchanged stamp.
func TestRowStampRandomWrites(t *testing.T) {
	for seed := range int64(8) {
		randomWrites(t, rand.New(rand.NewSource(seed)), stampPieces)
	}
}

var stampPieces = []string{
	"abc", "x", "\xe4\xb8\x96", "\r\n", "\n", "\x1b[31m", "\x1b[m", "\x1b[2K", "\x1b[K", "\x1b[1K",
	"\x1b[J", "\x1b[1J", "\x1b[2J", "\x1b[L", "\x1b[2M", "\x1b[3@", "\x1b[2P", "\x1b[4X",
	"\x1b[S", "\x1b[2T", "\x1b[2;4r", "\x1b[r", "\x1b[?1049h", "\x1b[?1049l", "\x1bM", "\x1bD",
	"\x1b[b", "\x1b#8", "\x1b[?6h", "\x1b[?6l", "\x1b[?69h\x1b[2;5s", "\x1b[?69l", "\t", "\x08",
}

func randomWrites(t *testing.T, rng *rand.Rand, pieces []string) {
	randomWritesOn(t, NewEmulator(9, 6), rng, pieces)
}

func randomWritesOn(t *testing.T, e stampedTerminal, rng *rand.Rand, pieces []string) {
	t.Helper()
	for i := range 3000 {
		var input string
		switch rng.Intn(5) {
		case 0:
			input = "\x1b[" + string(rune('1'+rng.Intn(6))) + ";" + string(rune('1'+rng.Intn(9))) + "H"
		default:
			input = pieces[rng.Intn(len(pieces))]
		}
		before, rows := snapshotAll(e)
		_, _ = e.Write([]byte(input))
		checkStamps(t, "step "+string(rune('0'+i%10))+" "+input, e, before, rows)
		if i%500 == 499 {
			e.Resize(7+rng.Intn(5), 4+rng.Intn(4))
		}
	}
}
