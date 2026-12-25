package chart

import (
	"math"
	"testing"
	"time"

	"tuios.dev/plot"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// BenchmarkChartDraw measures drawing a cached 100x20 plot.Grid into a ui.Frame.
func BenchmarkChartDraw(b *testing.B) {
	th := token.MustDerive(token.Seeds{Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7")}).Fit(token.TrueColor)
	f := ui.NewFrame(200, 50, th)
	f.Begin(time.Unix(1000, 0))
	vals := make([]float64, 120)
	for i := range vals {
		vals[i] = 50 + 40*math.Sin(float64(i)/7)
	}
	g := plot.Line{Axis: true, Fill: true, Fade: true, Series: []plot.Series{{Name: "a", Values: vals}}}.Draw(100, 20, plot.Braille)
	Draw(f, 4, 4, g)
	b.ReportAllocs()
	for b.Loop() {
		Draw(f, 4, 4, g)
	}
}
