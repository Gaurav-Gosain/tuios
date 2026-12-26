package vt

import (
	"fmt"
	"math/rand"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func cellsAgree(t *testing.T, g *grid, b *uv.Buffer, what string) {
	t.Helper()
	for y := range b.Height() {
		for x := range b.Width() {
			c, _ := g.at(x, y)
			got := uv.EmptyCell
			if !c.blank() {
				got = g.tab.decode(c)
			}
			want := b.CellAt(x, y)
			if !got.Equal(want) && !(got.IsZero() && want.IsZero()) {
				t.Fatalf("after %s: cell (%d,%d) decodes to %#v, uv.Buffer holds %#v", what, x, y, got, want)
			}
		}
	}
}

// TestGridCompactsItsTablesUnderManyStyles writes three times as many styles
// as the style table keeps before it compacts, a truecolor gradient over a
// small grid with links and clusters in it, and holds every cell to a
// uv.Buffer that took the same writes.
func TestGridCompactsItsTablesUnderManyStyles(t *testing.T) {
	const w, h = 12, 5
	g := newGrid(w, h)
	b := uv.NewBuffer(w, h)
	rng := rand.New(rand.NewSource(1))
	gen := g.tabGen
	for i := range 3 * minStyleCap {
		x, y := rng.Intn(w), rng.Intn(h)
		c := &uv.Cell{Content: string(rune('a' + i%26)), Width: 1,
			Style: uv.Style{Fg: ansi.RGBColor{R: uint8(i), G: uint8(i >> 8), B: 7}}}
		switch i % 9 {
		case 0:
			c.Content = string(rune('a'+i%26)) + "\u0301"
		case 1:
			c.Link = uv.Link{URL: fmt.Sprintf("https://example.com/%d", i%5)}
		case 2:
			c.Content, c.Width = "漢", 2
		}
		g.SetCell(x, y, c)
		b.SetCell(x, y, c)
		if i%997 == 0 {
			cellsAgree(t, g, b, fmt.Sprintf("write %d", i))
			gridsAgree(t, g, b, fmt.Sprintf("write %d", i))
		}
	}
	cellsAgree(t, g, b, "the last write")
	gridsAgree(t, g, b, "the last write")
	if n := g.tabGen - gen; n < 2 {
		t.Fatalf("the tables compacted %d times, want at least 2", n)
	}
	if len(g.tab.styles) > g.styleCap {
		t.Fatalf("the style table holds %d styles, over its cap of %d", len(g.tab.styles), g.styleCap)
	}
}

// TestPrintDecodesNothing pins that printing reads compact cells: a screen
// nobody reads keeps no uv.Cell mirror of any row, whatever it printed.
func TestPrintDecodesNothing(t *testing.T) {
	e := NewEmulator(40, 6)
	for i := range 30 {
		fmt.Fprintf(e, "line %d \x1b[31mred\x1b[m 漢字 e\u0301 \x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\\r\n", i)
		e.WriteString("\x1b[2;3H\x1b[2@\x1b[P\x1b[1L\x1b[1M\x1b[K")
	}
	for y := range e.scr.buf.rows {
		if e.scr.buf.rows[y].mirror != nil {
			t.Fatalf("row %d has a mirror, but nothing read the screen", y)
		}
	}
	if c := e.CellAt(0, 0); c == nil || e.scr.buf.rows[0].mirror != nil {
		t.Fatal("CellAt failed or pinned a mirror on the row it read")
	}
	if c := e.CellAt(0, 0); c.Content != "l" {
		t.Fatalf("row 0 starts with %q, want a plain cell", c.Content)
	}
	if row := e.RowCells(0); row == nil || e.scr.buf.rows[0].mirror == nil {
		t.Fatal("RowCells made no mirror of the row it read")
	}
	e.ReleaseReflowScratch()
	if e.scr.buf.rows[0].mirror != nil {
		t.Fatal("ReleaseReflowScratch kept a row mirror")
	}
}
