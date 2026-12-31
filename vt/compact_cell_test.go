package vt

import (
	"image/color"
	"math/rand/v2"
	"testing"
	"unsafe"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

type funcColor struct {
	rgba func() (r, g, b, a uint32)
}

func (c funcColor) RGBA() (r, g, b, a uint32) { return c.rgba() }

var cellContents = []string{
	" ", "", "a", "~", "\x00", "\x7f", "é", "─", "█", "世", "\ufffd",
	"\xff", "a\xff", "e\u0301", "👍", "👩‍💻", "🇯🇵", "\U0010ffff",
}

func cellColors() []color.Color {
	return []color.Color{
		nil,
		ansi.Red,
		ansi.BrightWhite,
		ansi.IndexedColor(0),
		ansi.IndexedColor(208),
		ansi.RGBColor{R: 1, G: 2, B: 3},
		color.RGBA{R: 1, G: 2, B: 3, A: 0xff},
		color.RGBA{R: 1, G: 2, B: 3, A: 0x80},
		color.NRGBA{R: 9, G: 8, B: 7, A: 0xff},
		funcColor{rgba: func() (r, g, b, a uint32) { return 0, 0, 0xffff, 0xffff }},
	}
}

func randomCell(rng *rand.Rand, colors []color.Color) uv.Cell {
	c := uv.Cell{
		Content: cellContents[rng.IntN(len(cellContents))],
		Width:   rng.IntN(3),
	}
	if rng.IntN(3) == 0 {
		return c
	}
	c.Style = uv.Style{
		Fg:             colors[rng.IntN(len(colors))],
		Bg:             colors[rng.IntN(len(colors))],
		UnderlineColor: colors[rng.IntN(len(colors))],
		Underline:      uv.Underline(rng.IntN(6)),
		Attrs:          uint8(rng.IntN(256)),
	}
	if rng.IntN(4) == 0 {
		c.Link = uv.Link{URL: "https://example.com/" + string(rune('a'+rng.IntN(3))), Params: "id=" + string(rune('0'+rng.IntN(2)))}
	}
	return c
}

func sameCell(a, b *uv.Cell) bool {
	return a.Content == b.Content && a.Width == b.Width && a.Link == b.Link &&
		a.Style.Attrs == b.Style.Attrs && a.Style.Underline == b.Style.Underline &&
		sameCellColor(a.Style.Fg, b.Style.Fg) && sameCellColor(a.Style.Bg, b.Style.Bg) &&
		sameCellColor(a.Style.UnderlineColor, b.Style.UnderlineColor)
}

func sameCellColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if _, ok := a.(funcColor); ok {
		if _, ok := b.(funcColor); !ok {
			return false
		}
		ar, ag, ab, aa := a.RGBA()
		br, bg, bb, ba := b.RGBA()
		return ar == br && ag == bg && ab == bb && aa == ba
	}
	return a == b
}

// TestPackFixedColorMatchesScrollback holds the style table's copy of the
// colour packing to the scrollback's, which stays inline in its hot path.
func TestPackFixedColorMatchesScrollback(t *testing.T) {
	var sb Scrollback
	fixed := []color.Color{
		nil, ansi.Red, ansi.BrightWhite, ansi.IndexedColor(0), ansi.IndexedColor(255),
		ansi.RGBColor{R: 1, G: 2, B: 3}, ansi.RGBColor{R: 0xff, G: 0xff, B: 0xff},
		color.RGBA{R: 1, G: 2, B: 3, A: 0xff}, color.RGBA{A: 0xff},
	}
	for _, c := range fixed {
		got, ok := packFixedColor(c)
		if want := sb.packColor(c); !ok || got != want {
			t.Errorf("%#v: packFixedColor gives %#x (ok %v), the scrollback %#x", c, got, ok, want)
		}
	}
	interned := []color.Color{color.RGBA{R: 1, A: 0x80}, color.NRGBA{R: 1, A: 0xff}, cellColors()[len(cellColors())-1]}
	for _, c := range interned {
		if v, ok := packFixedColor(c); ok {
			t.Errorf("%#v: packFixedColor packs it as %#x, want an interned colour", c, v)
		}
	}
}

func TestCompactCellIsEightBytes(t *testing.T) {
	if n := unsafe.Sizeof(cell{}); n != 8 {
		t.Fatalf("cell is %d bytes, want 8", n)
	}
}

func TestCompactCellZeroIsEmptyCell(t *testing.T) {
	var tab cellTables
	got := tab.decode(cell{})
	if !sameCell(&got, &uv.EmptyCell) {
		t.Fatalf("zero cell decodes to %#v, want %#v", got, uv.EmptyCell)
	}
	c, ok := tab.encode(&uv.EmptyCell)
	if !ok || !c.blank() {
		t.Fatalf("uv.EmptyCell encodes to %#v (ok %v), want the zero cell", c, ok)
	}
}

func TestCompactCellRoundTrip(t *testing.T) {
	colors := cellColors()
	rng := rand.New(rand.NewPCG(1, 2))
	var tab cellTables
	for i := range 20000 {
		want := randomCell(rng, colors)
		c, ok := tab.encode(&want)
		if !ok {
			t.Fatalf("cell %d: encode of %#v failed", i, want)
		}
		got := tab.decode(c)
		if !sameCell(&got, &want) {
			t.Fatalf("cell %d: round trip of %#v gave %#v", i, want, got)
		}
	}
}

func TestCompactCellOnlyEmptyCellIsBlank(t *testing.T) {
	var tab cellTables
	for _, want := range []uv.Cell{{}, {Content: " "}, {Content: "", Width: 1}, {Content: "\x00", Width: 1}, {Content: " ", Width: 1, Style: uv.Style{Bg: ansi.Red}}} {
		c, ok := tab.encode(&want)
		if !ok {
			t.Fatalf("encode of %#v failed", want)
		}
		if c.blank() {
			t.Errorf("%#v encodes to the blank cell", want)
		}
		if got := tab.decode(c); !sameCell(&got, &want) {
			t.Errorf("round trip of %#v gave %#v", want, got)
		}
	}
}

func TestCompactCellStyleIDs(t *testing.T) {
	var tab cellTables
	red := uv.Style{Fg: ansi.Red}
	a, _ := tab.styleID(&red, &uv.Link{})
	b, _ := tab.styleID(&uv.Style{Fg: ansi.Red}, &uv.Link{})
	if a == 0 || a != b {
		t.Fatalf("equal styles got ids %d and %d, want one id other than 0", a, b)
	}
	if c, _ := tab.styleID(&red, &uv.Link{URL: "x"}); c == a {
		t.Fatalf("the style with a link shares id %d with the style without one", c)
	}
	if c, _ := tab.styleID(&uv.Style{Fg: color.RGBA{R: 0x80, A: 0xff}}, &uv.Link{}); c == a {
		t.Fatal("ansi.Red and an RGBA colour share an id")
	}
	if id, _ := tab.styleID(&uv.Style{}, &uv.Link{}); id != 0 {
		t.Fatalf("the default pen got id %d, want 0", id)
	}
	n := uv.Style{Fg: color.NRGBA{R: 1, A: 0xff}}
	x, _ := tab.styleID(&n, &uv.Link{})
	y, _ := tab.styleID(&n, &uv.Link{})
	if x != y {
		t.Fatalf("an interned colour got ids %d and %d", x, y)
	}
	if z, _ := tab.styleID(&uv.Style{Bg: color.NRGBA{R: 1, A: 0xff}}, &uv.Link{}); z == x {
		t.Fatal("one interned colour as the foreground and as the background got one id")
	}
}

func TestCompactCellTableFull(t *testing.T) {
	var tab cellTables
	for i := 1; i < maxCellStyles; i++ {
		st := uv.Style{Fg: ansi.RGBColor{R: uint8(i), G: uint8(i >> 8)}}
		if id, ok := tab.styleID(&st, &uv.Link{}); !ok || int(id) != i {
			t.Fatalf("style %d got id %d (ok %v)", i, id, ok)
		}
	}
	full := uv.Cell{Content: "x", Width: 1, Style: uv.Style{Bg: ansi.Blue}}
	if _, ok := tab.encode(&full); ok {
		t.Fatal("encode into a full style table reported success")
	}
	old := uv.Cell{Content: "x", Width: 1, Style: uv.Style{Fg: ansi.RGBColor{R: 5}}}
	if _, ok := tab.encode(&old); !ok {
		t.Fatal("encode of a style the full table holds failed")
	}
	plain := uv.Cell{Content: "x", Width: 1}
	if _, ok := tab.encode(&plain); !ok {
		t.Fatal("encode of the default pen into a full table failed")
	}
}

func TestCompactCellCompact(t *testing.T) {
	colors := cellColors()
	rng := rand.New(rand.NewPCG(3, 4))
	var tab cellTables
	var want []uv.Cell
	var rows [][]cell
	for y := range 8 {
		row := make([]cell, 40)
		for x := range row {
			c := randomCell(rng, colors)
			e, ok := tab.encode(&c)
			if !ok {
				t.Fatal("encode failed")
			}
			row[x] = e
			if y%2 == 0 {
				want = append(want, c)
			}
		}
		if y%2 == 0 {
			rows = append(rows, row)
		}
	}
	styles, clusters := len(tab.styles), len(tab.clusters)
	tab.compact(rows)
	if len(tab.styles) >= styles || len(tab.clusters) > clusters {
		t.Fatalf("compact of half the rows went from %d styles and %d clusters to %d and %d", styles, clusters, len(tab.styles), len(tab.clusters))
	}
	i := 0
	for _, row := range rows {
		for _, c := range row {
			got := tab.decode(c)
			if !sameCell(&got, &want[i]) {
				t.Fatalf("cell %d after compact: %#v, want %#v", i, got, want[i])
			}
			i++
		}
	}
	tab.compact(nil)
	if len(tab.styles) != 0 || len(tab.clusters) != 0 || len(tab.extra) != 0 || len(tab.links) != 0 {
		t.Fatalf("compact with no rows kept %d styles, %d clusters, %d extra, %d links", len(tab.styles), len(tab.clusters), len(tab.extra), len(tab.links))
	}
}

func TestCompactCellEncodeDoesNotAllocate(t *testing.T) {
	var tab cellTables
	cells := []uv.Cell{
		{Content: "a", Width: 1, Style: uv.Style{Fg: ansi.Red, Attrs: uv.AttrBold}},
		{Content: "👩‍💻", Width: 2, Style: uv.Style{Bg: ansi.RGBColor{R: 1}}, Link: uv.Link{URL: "https://example.com"}},
		{Content: "世", Width: 2},
		{Content: "é", Width: 1, Style: uv.Style{UnderlineColor: color.NRGBA{R: 1, A: 0xff}}},
	}
	for i := range cells {
		c, _ := tab.encode(&cells[i])
		tab.decode(c)
	}
	allocs := testing.AllocsPerRun(100, func() {
		for i := range cells {
			c, _ := tab.encode(&cells[i])
			tab.decode(c)
		}
	})
	if allocs != 0 {
		t.Fatalf("encode and decode of known cells made %v allocations, want 0", allocs)
	}
}
