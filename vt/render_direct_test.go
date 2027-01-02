package vt

import (
	"image/color"
	"math/rand"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestGridRenderDirectMatchesMirrorRender(t *testing.T) {
	e := NewEmulator(80, 12)
	defer func() { _ = e.Close() }()

	samples := []string{
		"plain ascii line with trailing spaces   \r\n",
		"\x1b[1;31mbold red\x1b[0m \x1b[38;5;208morange\x1b[48;2;10;20;30mtruecolor\x1b[0m\r\n",
		"\x1b]8;;https://example.com\x07link text\x1b]8;;\x07 after\r\n",
		"wide 界中 emoji 👨‍👩‍👧‍👦 combining e\u0301 regional 🇺🇸 flags\r\n",
		"\x1b[42m   styled spaces   \x1b[0m   \r\n",
	}
	for _, s := range samples {
		if _, err := e.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}

	got := e.Render()
	g := e.scr.buf
	var ref strings.Builder
	for y := range g.rows {
		if y > 0 {
			ref.WriteByte('\n')
		}
		if !g.rows[y].live {
			for range g.width {
				ref.WriteByte(' ')
			}
			continue
		}
		renderRowBreakingClusters(&ref, g.readLine(y, g.width))
	}
	if got != ref.String() {
		t.Fatalf("direct Render mismatch:\ngot:  %q\nwant: %q", got, ref.String())
	}
}

func renderRowBreakingClusters(b *strings.Builder, line uv.Line) {
	var pen uv.Style
	var link uv.Link
	blanks := 0
	prev := ""
	for x := range line {
		c := &line[x]
		if c.IsZero() {
			continue
		}
		if isBlankCell(c) {
			if !pen.IsZero() {
				b.WriteString(ansi.ResetStyle)
				pen = uv.Style{}
			}
			if link.URL != "" {
				b.WriteString(ansi.ResetHyperlink())
				link = uv.Link{}
			}
			blanks++
			prev = " "
			continue
		}
		for ; blanks > 0; blanks-- {
			b.WriteByte(' ')
		}
		if clustersJoin(prev, c.Content) {
			b.WriteString(clusterBreak)
		}
		if c.Style.IsZero() && !pen.IsZero() {
			b.WriteString(ansi.ResetStyle)
			pen = uv.Style{}
		}
		if !penStyleEqual(&c.Style, &pen) {
			b.WriteString(penDiff(&pen, &c.Style))
			pen = c.Style
		}
		if c.Link != link && link.URL != "" {
			b.WriteString(ansi.ResetHyperlink())
			link = uv.Link{}
		}
		if c.Link != link {
			b.WriteString(ansi.SetHyperlink(c.Link.URL, c.Link.Params))
			link = c.Link
		}
		b.WriteString(c.String())
		prev = c.Content
	}
	for ; blanks > 0; blanks-- {
		b.WriteByte(' ')
	}
	if link.URL != "" {
		b.WriteString(ansi.ResetHyperlink())
	}
	if !pen.IsZero() {
		b.WriteString(ansi.ResetStyle)
	}
}

func TestPackedFastDiffMatchesReference(t *testing.T) {
	rgb := packedRGBTable()
	colors := []color.Color{
		nil,
		ansi.BasicColor(0), ansi.BasicColor(1), ansi.BasicColor(7), ansi.BasicColor(15),
		ansi.IndexedColor(0), ansi.IndexedColor(1), ansi.IndexedColor(7), ansi.IndexedColor(15),
		ansi.IndexedColor(16), ansi.IndexedColor(52), ansi.IndexedColor(208), ansi.IndexedColor(231), ansi.IndexedColor(255),
		ansi.RGBColor{R: 0, G: 0, B: 0},
		ansi.RGBColor{R: 255, G: 255, B: 255},
		ansi.RGBColor{R: 12, G: 34, B: 56},
		color.RGBA{R: 12, G: 34, B: 56, A: 0xff},
	}
	for i, ca := range colors {
		pa, oka := packFixedColor(ca)
		if !oka {
			t.Fatalf("color %d failed to pack", i)
		}
		for j, cb := range colors {
			pb, okb := packFixedColor(cb)
			if !okb {
				t.Fatalf("color %d failed to pack", j)
			}
			got, ok := packedColorEqual(pa, pb, rgb)
			if !ok {
				t.Fatalf("packedColorEqual(%d, %d) returned ok=false", i, j)
			}
			if want := penColorEqual(ca, cb); got != want {
				t.Fatalf("packedColorEqual(%T(%v), %T(%v)) = %v, want %v", ca, ca, cb, cb, got, want)
			}
		}
	}

	rng := rand.New(rand.NewSource(99))
	g := newGrid(64, 16)
	glyphs := []string{"a", "Z", "█", "▓", " ", "界"}
	for y := range 16 {
		for x := 0; x < 64; x++ {
			var st uv.Style
			if rng.Intn(5) != 0 {
				st.Fg = colors[rng.Intn(len(colors))]
			}
			if rng.Intn(3) == 0 {
				st.Bg = colors[rng.Intn(len(colors))]
			}
			if rng.Intn(8) == 0 {
				st.Attrs = uint8(rng.Intn(4))
			}
			var lk uv.Link
			if rng.Intn(20) == 0 {
				lk = uv.Link{URL: "https://example.com"}
			}
			ch := glyphs[rng.Intn(len(glyphs))]
			w := 1
			if ch == "界" {
				if x+1 >= 64 {
					ch = "a"
				} else {
					w = 2
				}
			}
			g.SetCell(x, y, &uv.Cell{Content: ch, Width: w, Style: st, Link: lk})
			if w == 2 {
				x++
			}
		}
	}
	var ref strings.Builder
	for y := range g.rows {
		if y > 0 {
			ref.WriteByte('\n')
		}
		renderRowBreakingClusters(&ref, g.readLine(y, g.width))
	}
	for pass := range 2 {
		if got := g.Render(); got != ref.String() {
			t.Fatalf("pass %d: Render mismatch:\ngot:  %q\nwant: %q", pass, got, ref.String())
		}
	}
}
