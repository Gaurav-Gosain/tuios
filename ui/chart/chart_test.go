package chart

import (
	"strings"
	"testing"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

var seeds = token.Seeds{
	Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7"),
	Success: token.Hex("#9ece6a"), Warning: token.Hex("#e0af68"), Danger: token.Hex("#f7768e"), Info: token.Hex("#7dcfff"),
}

func frame(d token.Depth) *ui.Frame {
	return ui.NewFrame(40, 6, token.MustDerive(seeds).Fit(d))
}

var cpu = []float64{12, 30, 22, 41, 35, 28, 50, 44, 31, 38, 61, 47}

// TestSparklineIsPlots holds the kit sparkline to plot's marks for the same
// values and scale.
func TestSparklineIsPlots(t *testing.T) {
	f := frame(token.TrueColor)
	Sparkline(f, 0, 0, 20, cpu, ui.Info)
	g := plot.Sparkline{Values: cpu, Min: 0, Max: 61}.Draw(20, 1, plot.Braille)
	if got, want := strings.TrimRight(f.Buf.String()[:strings.IndexByte(f.Buf.String(), '\n')], " "), g.String(); got != want {
		t.Fatalf("kit sparkline %q, plot %q", got, want)
	}
}

// TestColours checks that chart roles take the theme's tokens on the ground
// the chart sits on.
func TestColours(t *testing.T) {
	for _, d := range []token.Depth{token.TrueColor, token.Color256, token.Color16} {
		f := frame(d)
		th := f.Theme
		f.Begin(f.Now)
		prev := f.On(token.Surface, 0)
		g := plot.NewGrid(4, 1)
		g.Text(0, 0, "a", plot.Series1, false)
		g.Text(1, 0, "b", plot.Error, true)
		g.Text(2, 0, "c", plot.Dim, false)
		g.Text(3, 0, "d", plot.Fade(plot.Series1, 2), false)
		Draw(f, 1, 1, g)
		f.Restore(prev)
		st := func(x int) cell.Style { return f.Buf.Tab.StyleOf(f.Buf.At(x, 1).Style) }
		ground := cell.Color(th.Fill(token.Surface, 0).Bg)
		for x := 1; x <= 4; x++ {
			if st(x).Bg != ground {
				t.Errorf("%s: cell %d is on %v, not the surface %v", d, x, st(x).Bg, ground)
			}
		}
		if st(1).Fg != cell.Color(th.Series(0)) {
			t.Errorf("%s: series1 is %v, want %v", d, st(1).Fg, th.Series(0))
		}
		if st(2).Fg != cell.Color(th.Family(token.Danger, token.Surface, 0).Text.Color) || st(2).Attrs&cell.Bold == 0 {
			t.Errorf("%s: error is %+v", d, st(2))
		}
		if st(3).Fg != cell.Color(th.Ink(token.Surface, 0).Muted.Color) {
			t.Errorf("%s: dim is %v", d, st(3).Fg)
		}
		if d != token.Color16 && st(4).Fg == st(1).Fg {
			t.Errorf("%s: a fade is the base colour", d)
		}
	}
}

// TestNoAlloc holds a warm sparkline and a warm painted chart to no
// allocation.
func TestNoAlloc(t *testing.T) {
	f := frame(token.Color256)
	g := plot.Bar{Values: cpu, Axis: true}.Draw(30, 5, plot.Braille)
	draw := func() {
		f.Begin(f.Now)
		Sparkline(f, 0, 0, 20, cpu, ui.Accent)
		Draw(f, 0, 1, g)
	}
	draw()
	if n := testing.AllocsPerRun(100, draw); n != 0 {
		t.Errorf("a warm chart frame allocates %v times", n)
	}
}

func BenchmarkSparkline(b *testing.B) {
	f := frame(token.TrueColor)
	b.ReportAllocs()
	for b.Loop() {
		Sparkline(f, 0, 0, 30, cpu, ui.Accent)
	}
}
