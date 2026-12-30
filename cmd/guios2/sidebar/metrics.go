package sidebar

import (
	"fmt"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

// MetricsSample holds system CPU and memory figures and recent sparkline points
// (each in [0, 1]) shown above the sidebar footer.
type MetricsSample struct {
	CPUPercent int
	RAMGB      float64
	CPUCurve   []float32
	RAMCurve   []float32
}

var (
	metricsBox = s.Of(s.Width(s.Fill), s.Padding(6, 8, 8, 8), s.Gap(6), s.NoShrink(true))
	metricRow  = s.Of(s.Direction(s.Horizontal), s.Height(20), s.Gap(8), s.Align(s.Center))
	metricIcon = s.Of(s.Width(14), s.Height(14), s.NoShrink(true))
	metricTxt  = s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.FontFeatures("tnum"), s.Grow(1), s.SingleLine(true))
	sparkBox   = s.Of(s.Width(76), s.Height(16), s.NoShrink(true))
)

var (
	cpuIcon = lucide(`<path d="M2 12h4l2.5-6 4 12 2.5-6H22"/>`)
	ramIcon = lucide(`<rect width="18" height="7" x="3" y="4" rx="1.5"/><rect width="18" height="7" x="3" y="13" rx="1.5"/><line x1="7" x2="7.01" y1="7.5" y2="7.5"/><line x1="7" x2="7.01" y1="16.5" y2="16.5"/>`)
)

func (sb *Sidebar) metricsSection() {
	if sb.o.Metrics == nil {
		return
	}
	ui.Column().Style(metricsBox).Children(func() {
		metricLine(cpuIcon, func() string { return fmt.Sprintf("CPU %d%%", sb.o.Metrics.Get().CPUPercent) },
			func() []float32 { return sb.o.Metrics.Get().CPUCurve }, true)
		metricLine(ramIcon, func() string { return fmt.Sprintf("RAM %.1f GB", sb.o.Metrics.Get().RAMGB) },
			func() []float32 { return sb.o.Metrics.Get().RAMCurve }, false)
	})
}

func metricLine(ic *ui.SVG, label func() string, curve func() []float32, teal bool) {
	ui.Row().Style(metricRow).Children(func() {
		ui.Icon(ic).Style(metricIcon, s.TextColor(theme.Text3))
		ui.Text(label).Style(metricTxt, s.TextColor(theme.Text2))
		var box ui.Element
		ui.Box().Ref(&box).Style(sparkBox).Draw(func(p *ui.Painter, r ui.Rect) {
			pts := curve()
			if len(pts) < 2 {
				return
			}
			l, d := theme.Palettes(theme.Hue.Peek())
			col := s.LightDark(l.Accent, d.Accent)
			if teal {
				col = s.LightDark(s.Hex("#1e7e6c"), s.Hex("#5ec9b5"))
			}
			fillCol := col.Alpha(0.16)
			step := r.W / float32(len(pts)-1)
			xy := make([][2]float32, len(pts))
			for i, v := range pts {
				if v < 0.05 {
					v = 0.05
				}
				if v > 1 {
					v = 1
				}
				xy[i] = [2]float32{r.X + float32(i)*step, r.Y + r.H - 1.5 - v*(r.H-3)}
			}
			var stroke ui.Path
			stroke.MoveTo(xy[0][0], xy[0][1])
			for i := 1; i < len(xy); i++ {
				mx := (xy[i-1][0] + xy[i][0]) / 2
				my := (xy[i-1][1] + xy[i][1]) / 2
				stroke.QuadTo(xy[i-1][0], xy[i-1][1], mx, my)
			}
			last := xy[len(xy)-1]
			stroke.LineTo(last[0], last[1])
			var fill ui.Path
			fill.MoveTo(xy[0][0], r.Y+r.H)
			fill.LineTo(xy[0][0], xy[0][1])
			for i := 1; i < len(xy); i++ {
				mx := (xy[i-1][0] + xy[i][0]) / 2
				my := (xy[i-1][1] + xy[i][1]) / 2
				fill.QuadTo(xy[i-1][0], xy[i-1][1], mx, my)
			}
			fill.LineTo(last[0], last[1])
			fill.LineTo(last[0], r.Y+r.H)
			fill.Close()
			p.FillPath(&fill, fillCol)
			p.StrokePath(&stroke, 1.5, col)
		})
		ui.Effect(func() {
			curve()
			theme.Hue.Get()
			theme.AccentHue.Get()
			box.Repaint()
		})
	})
}
