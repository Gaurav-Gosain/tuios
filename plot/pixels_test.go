package plot

import (
	"math"
	"testing"
)

func TestPixelsPaint(t *testing.T) {
	p := (&Pixels{}).Reset(4, 2)
	p.Set(0, 0, Series1)
	p.Set(1, 1, Series2)
	p.Set(2, 0, Series1)
	p.Set(2, 1, Series1)
	p.Set(3, 0, Series1)
	p.Set(3, 1, Series2)
	g := NewGrid(4, 1)
	p.Paint(g, 0, 0)
	want := []Cell{
		{Text: "▀", Width: 1, Role: Series1},
		{Text: "▄", Width: 1, Role: Series2},
		{Width: 1, Bg: Series1},
		{Text: "▀", Width: 1, Role: Series1, Bg: Series2},
	}
	for x, w := range want {
		if c := g.At(x, 0); c != w {
			t.Errorf("cell %d = %+v, want %+v", x, c, w)
		}
	}
}

func TestDither(t *testing.T) {
	for y := range 4 {
		for x := range 4 {
			if k := Dither(x, y, 0, 3); k != 0 {
				t.Errorf("t=0 at %d,%d gives %d", x, y, k)
			}
			if k := Dither(x, y, 1, 3); k != 3 {
				t.Errorf("t=1 at %d,%d gives %d", x, y, k)
			}
		}
	}
	sum := 0
	for y := range 4 {
		for x := range 4 {
			sum += Dither(x, y, 0.5, 3)
		}
	}
	if mean := float64(sum) / 16; math.Abs(mean-1.5) > 0.1 {
		t.Errorf("mean step at t=0.5 is %v, want 1.5", mean)
	}
}

// TestBodyStep holds the area body to flat bands: the top pixel keeps the
// full colour, the body runs from bodyFade to MaxFade, and only a strip
// where two bands meet is dithered.
func TestBodyStep(t *testing.T) {
	const span = 40.0
	if k := bodyStep(0, 0, 0.5, span); k != 0 {
		t.Errorf("the top pixel is step %d, want 0", k)
	}
	mixed, rows, last := 0, 0, 0.0
	for depth := 1.0; depth <= span+1; depth += 0.25 {
		lo, hi, sum := MaxFade, 0, 0
		for y := range 4 {
			for x := range 4 {
				k := bodyStep(x, y, depth, span)
				lo, hi, sum = min(lo, k), max(hi, k), sum+k
			}
		}
		if lo < bodyFade || hi > MaxFade {
			t.Fatalf("depth %v: steps %d to %d", depth, lo, hi)
		}
		if mean := float64(sum) / 16; mean+1e-9 < last {
			t.Fatalf("depth %v: mean step %v falls from %v", depth, mean, last)
		} else {
			last = mean
		}
		if lo != hi {
			mixed++
		}
		rows++
	}
	if f := float64(mixed) / float64(rows); f > 1.0/ditherBands+0.05 {
		t.Errorf("%.0f%% of the body is dithered, want at most a third", f*100)
	}
}

func TestDigits(t *testing.T) {
	d := Digits{Text: "1,553"}
	if w := d.Width(Blocks); w != 17 {
		t.Errorf("width = %d, want 17", w)
	}
	g := d.DrawTo(nil, Blocks)
	if g.W != 17 || g.H != 3 {
		t.Fatalf("grid is %dx%d", g.W, g.H)
	}
	if c := g.At(4, 2); c.Text != "█" {
		t.Errorf("comma tail = %q, want a full block below the line", c.Text)
	}
	if g := (Digits{Text: "42"}).DrawTo(nil, ASCII); g.At(0, 1).Text != "4" || !g.At(0, 1).Bold {
		t.Errorf("ascii digits = %+v", g.At(0, 1))
	}
}

func dashSeries() Line {
	var a, b []float64
	for i := range 120 {
		x := float64(i)
		v := 1180 + 160*math.Sin(x/11) + 90*math.Sin(x/4.3) + 3*x
		a, b = append(a, v), append(b, v*(0.7+0.08*math.Sin(x/7)))
	}
	return Line{Fill: true, Fade: true, Axis: true, Series: []Series{{Values: a}, {Values: b}}}
}

func TestFadeAreaKeepsBackSeries(t *testing.T) {
	l := dashSeries()
	for _, w := range []int{40, 66, 72, 118} {
		for _, h := range []int{6, 8, 9, 20} {
			g := l.DrawTo(nil, w, h, Braille)
			x0, pw := l.span(w, h)
			for x := x0; x < x0+pw; x++ {
				back := false
				for y := range g.H {
					c := g.At(x, y)
					if base, _ := c.Role.Faded(); base == Series1 && c.Text != "" {
						back = true
					}
					if base, _ := c.Bg.Faded(); base == Series1 {
						back = true
					}
				}
				if !back {
					t.Errorf("%dx%d: column %d lost the back series", w, h, x)
				}
			}
		}
	}
}

func TestColumnIndex(t *testing.T) {
	l := dashSeries()
	for _, w := range []int{40, 72, 200} {
		for i := range 120 {
			x, ok := l.Column(w, 10, i)
			if !ok {
				t.Fatalf("w=%d: no column for %d", w, i)
			}
			j, ok := l.Index(w, 10, x)
			if !ok {
				t.Fatalf("w=%d: no index at %d", w, x)
			}
			if c, _ := l.Column(w, 10, j); c != x {
				t.Errorf("w=%d: value %d at column %d maps back to %d at column %d", w, i, x, j, c)
			}
		}
	}
	if _, ok := l.Index(72, 10, 0); ok {
		t.Error("the axis column has an index")
	}
}

func TestMark(t *testing.T) {
	l := dashSeries()
	l.Marked, l.Mark = true, 60
	g := l.DrawTo(nil, 72, 10, Braille)
	x, _ := l.Column(72, 10, 60)
	dots := 0
	for y := range g.H {
		if g.At(x, y).Text == "●" {
			dots++
		}
	}
	if dots == 0 || dots > 2 {
		t.Errorf("%d dots on the mark, want 1 or 2", dots)
	}
	if g.At(x, 0).Text != "│" {
		t.Errorf("no hairline at the top of the mark: %+v", g.At(x, 0))
	}
}
