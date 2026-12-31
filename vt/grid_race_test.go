package vt

import (
	"image/color"
	"sync"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

// TestGridConcurrentReaders runs CellAt, Render and String from several
// goroutines on one grid, as the daemon does under a read lock. Each round
// first writes, with no reader running, cells that leave dirty spans and runes
// the rune table has not seen. Run it with -race.
func TestGridConcurrentReaders(t *testing.T) {
	const w, h, readers, rounds = 40, 8, 8, 20
	g := newGrid(w, h)
	next := rune(0x4e00)
	for round := range rounds {
		for y := range h {
			for x := 0; x < w; x += 3 {
				g.SetCell(x, y, &uv.Cell{Content: string(next), Width: 1})
				next++
			}
			if round%2 == 1 {
				g.SetCell(1, y, &uv.Cell{Content: string(next), Width: 2})
				next++
				g.printASCII(10, y, []byte("abc"), &uv.Cell{Width: 1})
			}
		}
		var wg sync.WaitGroup
		for i := range readers {
			wg.Go(func() {
				switch i % 4 {
				case 0:
					_ = g.Render()
				case 1:
					_ = g.String()
				}
				for y := range h {
					for x := range w {
						if c := g.CellAt(x, y); c == nil {
							t.Errorf("CellAt(%d, %d) = nil", x, y)
						}
					}
				}
			})
		}
		wg.Wait()
		for y := range h {
			for x := range w {
				got, want := g.CellAt(x, y), cellOf(g, x, y)
				if got.Content != want.Content || got.Width != want.Width {
					t.Fatalf("round %d: CellAt(%d, %d) = %q/%d, want %q/%d", round, x, y, got.Content, got.Width, want.Content, want.Width)
				}
			}
		}
	}
}

func cellOf(g *grid, x, y int) uv.Cell {
	c, _ := g.at(x, y)
	if c.blank() {
		return uv.EmptyCell
	}
	return g.tab.decode(c)
}

func TestGridConcurrentColorReaders(t *testing.T) {
	g := newGrid(128, 1)
	for x := range 128 {
		g.SetCell(x, 0, &uv.Cell{Content: "x", Width: 1, Style: uv.Style{Fg: color.RGBA{R: uint8(x), A: 255}}, Link: uv.Link{URL: "https://example.org/"}})
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 8 {
				_ = g.Render()
				for x := range 128 {
					c := g.CellAt(x, 0)
					if c.Style.Fg != (color.RGBA{R: uint8(x), A: 255}) || c.Link.URL != "https://example.org/" {
						t.Errorf("wrong style in column %d", x)
						return
					}
				}
			}
		})
	}
	wg.Wait()
}

type wrappedColor struct{ value any }

func (c wrappedColor) RGBA() (uint32, uint32, uint32, uint32) {
	return 1, 2, 3, 4
}

func TestStyleWithUncomparableValue(t *testing.T) {
	var tab cellTables
	st := uv.Style{Fg: wrappedColor{[]byte{1}}}
	for range 2 {
		id, ok := tab.styleID(&st, &uv.Link{})
		if !ok || id == 0 {
			t.Fatal("style lost")
		}
	}
}
