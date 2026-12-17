package plot

import (
	"strings"
	"testing"

	"tuios.dev/cell"
)

// TestDrawToReuse draws every golden case into one reused grid and holds it
// to what a fresh grid shows.
func TestDrawToReuse(t *testing.T) {
	reused := map[string]func(g *Grid, w, h int, m Mode) *Grid{
		"bar": func(g *Grid, w, h int, m Mode) *Grid {
			return Bar{Values: pkgSecs, Labels: pkgNames, Horizontal: true}.DrawTo(g, w, h, m)
		},
		"sparkline": func(g *Grid, w, h int, m Mode) *Grid { return Sparkline{Values: runSecs}.DrawTo(g, w, h, m) },
		"line": func(g *Grid, w, h int, m Mode) *Grid {
			return Line{Axis: true, Series: []Series{{Values: runSecs}}}.DrawTo(g, w, h, m)
		},
		"pie":   func(g *Grid, w, h int, m Mode) *Grid { return Pie{Values: []float64{3, 1, 2}}.DrawTo(g, w, h, m) },
		"gauge": func(g *Grid, w, h int, m Mode) *Grid { return Gauge{Value: 0.4}.DrawTo(g, w, h, m) },
		"span":  func(g *Grid, w, _ int, m Mode) *Grid { return Span{Start: 2, End: 5, Max: 10}.DrawTo(g, w, m) },
	}
	g := NewGrid(60, 12)
	for _, c := range cases {
		g.Text(0, 0, "dirty", Fg, true)
		g = c.draw(c.w, c.h, Braille)
		for name, draw := range reused {
			for _, size := range [][2]int{{40, 8}, {12, 1}, {70, 14}} {
				want := draw(nil, size[0], size[1], Braille)
				got := draw(g, size[0], size[1], Braille)
				if dump(got) != dump(want) {
					t.Fatalf("%s at %v after %s: a reused grid draws\n%s\nwant\n%s", name, size, c.name, dump(got), dump(want))
				}
			}
		}
	}
}

// TestPaint paints every golden case into a cell buffer and reads the text
// and the style of each cell back.
func TestPaint(t *testing.T) {
	for _, c := range cases {
		g := c.draw(c.w, c.h, Braille)
		b := cell.NewBuffer(c.w+4, c.h+2, nil)
		pal := &Palette{Tab: b.Tab}
		g.Paint(b, 2, 1, pal)
		for y := range g.H {
			for x := range g.W {
				gc, bc := g.At(x, y), b.At(x+2, y+1)
				if gc.Width == 0 {
					continue
				}
				if gc.Text == "" && gc.Bg == None {
					if !bc.IsBlank() || bc.Style != 0 {
						t.Fatalf("%s %d,%d: a blank cell painted %+v", c.name, x, y, bc)
					}
					continue
				}
				text := gc.Text
				if text == "" {
					text = " "
				}
				got := b.Tab.ClusterOf(bc.Rune)
				if bc.Flags&cell.FlagCluster == 0 {
					got = string(rune(bc.Rune))
				}
				if got != text || bc.Width != gc.Width {
					t.Fatalf("%s %d,%d: painted %q wide %d, want %q wide %d", c.name, x, y, got, bc.Width, text, gc.Width)
				}
				fg := gc.Role
				if fg == None {
					fg = Fg
				}
				st := b.Tab.StyleOf(bc.Style)
				if st.Fg != ANSI(fg) || gc.Bg != None && st.Bg != ANSI(gc.Bg) || gc.Bold != (st.Attrs&cell.Bold != 0) {
					t.Fatalf("%s %d,%d: style %+v for %s on %s", c.name, x, y, st, gc.Role, gc.Bg)
				}
			}
		}
		lines := strings.Split(b.String(), "\n")
		for y, want := range strings.Split(g.String(), "\n") {
			if got := strings.TrimRight(strings.TrimPrefix(lines[y+1], "  "), " "); got != want {
				t.Fatalf("%s row %d: %q, want %q", c.name, y, got, want)
			}
		}
	}
}

func TestPaintClips(t *testing.T) {
	g := Bar{Values: pkgSecs, Labels: pkgNames, Horizontal: true}.Draw(40, 5, Braille)
	b := cell.NewBuffer(10, 3, nil)
	g.Paint(b, -5, -1, &Palette{Tab: b.Tab})
	g.Paint(b, 8, 2, &Palette{Tab: b.Tab})
	if b.W != 10 || b.H != 3 {
		t.Fatal("the buffer changed size")
	}
}

// TestPaintNoAlloc holds a warm chart frame to no allocation: a sparkline
// drawn into a reused grid and painted through a warm Styler.
func TestPaintNoAlloc(t *testing.T) {
	b := cell.NewBuffer(80, 4, nil)
	pal := &Palette{Tab: b.Tab}
	g := NewGrid(30, 3)
	s := Sparkline{Values: runSecs}
	frame := func() {
		g = s.DrawTo(g, 30, 3, Braille)
		g.Paint(b, 1, 0, pal)
	}
	frame()
	if n := testing.AllocsPerRun(100, frame); n != 0 {
		t.Errorf("a warm sparkline frame allocates %v times", n)
	}
}

func BenchmarkDraw(b *testing.B) {
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c.draw(c.w, c.h, Braille)
			}
		})
	}
}

func BenchmarkPaint(b *testing.B) {
	for _, c := range cases {
		g := c.draw(c.w, c.h, Braille)
		buf := cell.NewBuffer(c.w, c.h, nil)
		pal := &Palette{Tab: buf.Tab}
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				g.Paint(buf, 0, 0, pal)
			}
		})
	}
}
