package app

import (
	"math"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/ui"
	"tuios.dev/ui/chart"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "charts", Order: 30, New: func() Demo { return &chartsDemo{} }})
	register(Page{Name: "more charts", Order: 31, New: func() Demo { return &moreChartsDemo{} }})
}

var (
	frameMs  = []float64{8.1, 8.4, 9.0, 8.2, 11.5, 10.1, 9.4, 8.8, 12.9, 14.2, 11.0, 9.6, 9.1, 8.7, 10.4, 13.8, 12.1, 9.9, 9.2, 8.9, 9.5, 11.2, 10.0, 9.1}
	frameP95 = []float64{12.0, 12.8, 13.1, 12.5, 16.9, 15.2, 14.0, 13.6, 18.4, 21.0, 16.3, 14.5, 14.0, 13.2, 15.8, 20.1, 17.7, 14.9, 14.1, 13.8, 14.6, 16.4, 15.1, 14.0}
	pkgTime  = []float64{6.2, 4.8, 3.1, 1.4, 0.9}
	pkgName  = []string{"session", "app", "vt", "tape", "config"}
	rx       = []float64{2, 4, 3, 8, 12, 9, 6, 14, 22, 18, 11, 7, 5, 9, 13, 19, 25, 17, 10, 6, 4, 8, 12, 9}
	tx       = []float64{1, 1, 2, 3, 2, 4, 2, 5, 7, 4, 3, 2, 1, 3, 4, 6, 9, 5, 3, 2, 1, 2, 4, 3}
	langs    = []float64{61, 18, 9, 4, 2}
	langName = []string{"Go", "TypeScript", "Zig", "Shell", "Nix"}
	days     = []string{"mon", "tue", "wed", "thu", "fri"}
	hours    = []string{"00", "04", "08", "12", "16", "20"}
	commits  = [][]float64{{0, 1, 4, 6, 3, 1}, {0, 0, 5, 8, 6, 2}, {1, 0, 3, 7, 9, 4}, {0, 2, 6, 5, 4, 1}, {0, 0, 2, 3, 1, 0}}
)

type chartsDemo struct {
	line, bars, mirror, pie, heat, row *plot.Grid
	rx, tx                             []float64
}

func (d *chartsDemo) Update(ui.Event) ui.Action { return ui.Action{} }

// chartCards splits r into cols by rows cards with a gap, as rects.
func chartCards(r cell.Rect, cols, rows int) []cell.Rect {
	gw := (r.W - 2 - 2*(cols-1)) / cols
	gh := (r.H - 2 - 2*(rows-1)) / rows
	var out []cell.Rect
	for j := range rows {
		for i := range cols {
			out = append(out, cell.Rect{X: r.X + 1 + i*(gw+2), Y: r.Y + 1 + j*(gh+2), W: gw, H: gh})
		}
	}
	return out
}

// chartCard draws a card with a title and returns the rect a chart fills,
// and the context to put back.
func chartCard(f *ui.Frame, r cell.Rect, name, note string) (cell.Rect, ui.Ctx) {
	if r.Empty() {
		return cell.Rect{}, f.On(f.G, f.S)
	}
	prev := kit.Card(f, r, token.Surface)
	title(f, r, name, note)
	return cell.Rect{X: r.X + 2, Y: r.Y + 2, W: max(r.W-4, 0), H: max(r.H-3, 0)}, prev
}

// layout gives six cards: three by two when there is room, else two by
// two, and the last two cards get no room.
func layout(r cell.Rect) []cell.Rect {
	if r.W >= 100 && r.H >= 26 {
		return chartCards(r, 3, 2)
	}
	return append(chartCards(r, 2, 2), cell.Rect{}, cell.Rect{})
}

func (d *chartsDemo) Draw(f *ui.Frame, r cell.Rect) {
	cards := layout(r)
	m := chart.Mode(f)

	in, prev := chartCard(f, cards[0], "Frame time", "ms")
	d.line = plot.Line{Axis: in.W >= 24, Series: []plot.Series{{Name: "mean", Values: frameMs}, {Name: "p95", Values: frameP95}}}.DrawTo(d.line, in.W, in.H, m)
	chart.Draw(f, in.X, in.Y, d.line)
	f.Restore(prev)

	in, prev = chartCard(f, cards[1], "Slowest packages", "s")
	d.bars = plot.Bar{Values: pkgTime, Labels: pkgName, Horizontal: true, Thin: true, Guide: true,
		Roles:  []plot.Role{plot.Error, plot.Warning, plot.Series1, plot.Series1, plot.Series1},
		Format: func(v float64) string { return plot.Compact(v) + "s" }}.DrawTo(d.bars, in.W, min(in.H, len(pkgTime)), m)
	chart.Draw(f, in.X, in.Y, d.bars)
	f.Restore(prev)

	in, prev = chartCard(f, cards[2], "Traffic", "rx and tx")
	if d.rx == nil {
		for i := range 96 {
			d.rx = append(d.rx, rx[i%len(rx)]*(0.7+0.3*math.Sin(float64(i)/9)))
			d.tx = append(d.tx, tx[(i+5)%len(tx)]*(0.8+0.2*math.Cos(float64(i)/7)))
		}
	}
	d.mirror = plot.Mirror{Up: plot.Series{Name: "rx", Values: d.rx}, Down: plot.Series{Name: "tx", Values: d.tx}, Peaks: true}.DrawTo(d.mirror, in.W, in.H, m)
	chart.Draw(f, in.X, in.Y, d.mirror)
	f.Restore(prev)

	in, prev = chartCard(f, cards[3], "Languages", "lines")
	d.pie = plot.Pie{Values: langs, Labels: langName, Donut: true}.DrawTo(d.pie, in.W, in.H, m)
	chart.Draw(f, in.X, in.Y, d.pie)
	f.Restore(prev)

	in, prev = chartCard(f, cards[4], "Commits", "by hour")
	d.heat = plot.Heatmap{Values: commits, RowLabels: days, ColLabels: hours}.DrawTo(d.heat, in.W, in.H, m)
	chart.Draw(f, in.X, in.Y, d.heat)
	f.Restore(prev)

	in, prev = chartCard(f, cards[5], "Live", "last 24")
	y := in.Y
	lw := min(8, in.W/3)
	for i, row := range []struct {
		l    string
		v    []float64
		tone ui.Tone
	}{{"CPU", frameMs, ui.Info}, {"Memory", frameP95, ui.Accent}, {"Net", rx, ui.Success}} {
		if i >= in.H {
			break
		}
		f.Text(in.X, y, row.l, f.Style(ui.TextMuted, 0), lw)
		chart.Sparkline(f, in.X+lw, y, in.W-lw, row.v, row.tone)
		y++
	}
	for i, v := range []float64{0.62, 0.31} {
		if y+1 >= in.Y+in.H {
			break
		}
		y++
		f.Text(in.X, y, [...]string{"Disk", "Queue"}[i], f.Style(ui.TextMuted, 0), lw)
		d.row = plot.Gauge{Value: v, Role: chart.Role([...]ui.Tone{ui.Warning, ui.Accent}[i])}.DrawTo(d.row, in.W-lw, 1, m)
		chart.Draw(f, in.X+lw, y, d.row)
	}
	f.Restore(prev)
}

type moreChartsDemo struct {
	area, bar, hist, radar, tree, world *plot.Grid
	treemap                             plot.Treemap
	hvals                               []float64
}

func (d *moreChartsDemo) Update(ui.Event) ui.Action { return ui.Action{} }

func (d *moreChartsDemo) Draw(f *ui.Frame, r cell.Rect) {
	cards := layout(r)
	m := chart.Mode(f)
	if d.hvals == nil {
		for i := range 240 {
			d.hvals = append(d.hvals, 10+20*math.Exp(-float64((i%40-14)*(i%40-14))/60)+float64(i%7))
		}
		d.treemap = plot.TreemapOf([]plot.TreeItem{
			{Label: "app", Children: []plot.TreeItem{{Label: "render", Value: 40}, {Label: "input", Value: 18}}},
			{Label: "daemon", Children: []plot.TreeItem{{Label: "session", Value: 30}, {Label: "cli", Value: 10}}},
			{Label: "vt", Value: 22},
		}, nil)
	}

	in, prev := chartCard(f, cards[0], "Memory", "MB")
	d.area = plot.Line{Fill: true, Axis: in.H >= 4 && in.W >= 16, Series: []plot.Series{{Values: frameP95, Role: plot.Series3}}}.DrawTo(d.area, in.W, in.H, m)
	chart.Draw(f, in.X, in.Y, d.area)
	f.Restore(prev)

	in, prev = chartCard(f, cards[1], "Builds", "per day")
	d.bar = plot.Bar{Values: []float64{12, 18, 9, 22, 15, 6, 4}, Labels: []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}, Axis: in.H >= 4 && in.W >= 16}.DrawTo(d.bar, in.W, in.H, m)
	chart.Draw(f, in.X, in.Y, d.bar)
	f.Restore(prev)

	in, prev = chartCard(f, cards[2], "Latency", "ms")
	d.hist = plot.Histogram{Values: d.hvals, Bins: 12, Role: plot.Series2}.DrawTo(d.hist, in.W, in.H, m)
	chart.Draw(f, in.X, in.Y, d.hist)
	f.Restore(prev)

	in, prev = chartCard(f, cards[3], "Agents", "five axes")
	d.radar = plot.Radar{Axes: []string{"speed", "cost", "tools", "context", "recall"},
		Series: []plot.Series{{Name: "a", Values: []float64{4, 2, 3, 5, 3}}, {Name: "b", Values: []float64{2, 4, 5, 2, 4}}}, Max: 5, Rings: 4, Polygon: true}.DrawTo(d.radar, in.W, in.H, m)
	chart.Draw(f, in.X, in.Y, d.radar)
	f.Restore(prev)

	in, prev = chartCard(f, cards[4], "Code size", "lines")
	d.tree = d.treemap.DrawTo(d.tree, in.W, in.H, m)
	chart.Draw(f, in.X, in.Y, d.tree)
	f.Restore(prev)

	in, prev = chartCard(f, cards[5], "Visitors", "by country")
	d.world = plot.Map{Values: map[string]float64{"US": 410, "DE": 120, "IN": 90, "BR": 30, "JP": 60, "AE": 25, "AU": 12, "GB": 80}, Log: true}.DrawTo(d.world, in.W, in.H, m)
	chart.Draw(f, in.X, in.Y, d.world)
	f.Restore(prev)
}
