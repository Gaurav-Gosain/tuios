package app

import (
	"math"
	"strconv"

	"tuios.dev/ui/layout"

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

type cachedPlot struct {
	grid   *plot.Grid
	ver    uint64
	buf    *cell.Buffer
	bufVer uint64
	theme  *token.Fitted
	tab    *cell.Table
	gen    uint32
	g      token.Ground
	s      token.State
	base   uint16
}

func (c *cachedPlot) draw(f *ui.Frame, x, y int) {
	if c.grid == nil || c.grid.W <= 0 || c.grid.H <= 0 {
		return
	}
	dst := cell.Rect{X: x, Y: y, W: c.grid.W, H: c.grid.H}
	full := dst.Intersect(f.ClipRect()) == dst
	base := f.Style(ui.Surface, 0)
	gen := f.Buf.Tab.Gen()
	if full && c.buf != nil && c.bufVer == c.ver && c.theme == f.Theme &&
		c.tab == f.Buf.Tab && c.gen == gen && c.g == f.G && c.s == f.S &&
		c.base == base && c.buf.W == c.grid.W && c.buf.H == c.grid.H {
		c.buf.Blit(f.Buf, x, y, cell.Rect{W: c.buf.W, H: c.buf.H})
		return
	}
	chart.Draw(f, x, y, c.grid)
	if full {
		if c.buf == nil || c.tab != f.Buf.Tab {
			c.buf = cell.NewBuffer(c.grid.W, c.grid.H, f.Buf.Tab)
			c.tab = f.Buf.Tab
		} else if c.buf.W != c.grid.W || c.buf.H != c.grid.H {
			c.buf.Resize(c.grid.W, c.grid.H)
		}
		f.Buf.Blit(c.buf, 0, 0, dst)
		c.bufVer, c.theme, c.gen = c.ver, f.Theme, gen
		c.g, c.s, c.base = f.G, f.S, base
	}
}

type chartsDemo struct {
	cols, rows, cards        []cell.Rect
	drawn                    chartKey
	line, bars, mirror, heat cachedPlot
	heatLegend               *plot.Grid
	shares                   [5]*plot.Grid
	shareSwatch              [5]*plot.Grid
	shareLabels              [5]string
	gauges                   [2]*plot.Grid
	rx, tx                   []float64
}

func (d *chartsDemo) Update(ui.Event) ui.Action { return ui.Action{} }

func chartCard(f *ui.Frame, r cell.Rect, name, note string) (cell.Rect, ui.Ctx) {
	if r.Empty() {
		return cell.Rect{}, f.On(f.G, f.S)
	}
	prev := kit.Card(f, r, token.Surface)
	title(f, r, name, note)
	return cell.Rect{X: r.X + 2, Y: r.Y + 2, W: max(r.W-4, 0), H: max(r.H-3, 0)}, prev
}

func chartGrid(r cell.Rect, cols, rows, out []cell.Rect) ([]cell.Rect, []cell.Rect, []cell.Rect) {
	in := layout.Inset(r, 1, 2, 0, 2)
	cols = layout.Grid(in, 2, 34, 3, cols)
	n := (6 + len(cols) - 1) / len(cols)
	var itemBuf [6]layout.Item
	items := itemBuf[:n]
	for i := range items {
		items[i] = layout.Item{Min: 8, Grow: 1, Priority: n - i}
	}
	rows = layout.Column(in, 2, items, rows)
	out = out[:0]
	for i := range 6 {
		c, rw := i%len(cols), i/len(cols)
		if rw >= len(rows) || rows[rw].Empty() {
			out = append(out, cell.Rect{})
			continue
		}
		out = append(out, cell.Rect{X: cols[c].X, Y: rows[rw].Y, W: cols[c].W, H: rows[rw].H})
	}
	return cols, rows, out
}

func (d *chartsDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.cols, d.rows, d.cards = chartGrid(r, d.cols, d.rows, d.cards)
	cards := d.cards
	m := chart.Mode(f)
	key := chartKey{w: r.W, h: r.H, m: m}
	fresh := key != d.drawn
	d.drawn = key

	if d.rx == nil {
		for i := range 96 {
			d.rx = append(d.rx, rx[i%len(rx)]*(0.7+0.3*math.Sin(float64(i)/9)))
			d.tx = append(d.tx, tx[(i+5)%len(tx)]*(0.8+0.2*math.Cos(float64(i)/7)))
		}
		total := 0.0
		for _, v := range langs {
			total += v
		}
		for i, name := range langName {
			d.shareLabels[i] = name + " " + strconv.Itoa(int(langs[i]/total*100+0.5)) + "%"
			g := (&plot.Grid{}).Reset(1, 1)
			g.Text(0, 0, "■", plot.SeriesRole(i), false)
			d.shareSwatch[i] = g
		}
	}

	in, prev := chartCard(f, cards[0], "Frame time", "ms")
	if fresh || d.line.grid == nil {
		d.line.grid = plot.Line{Axis: in.W >= 24, Thick: true, Series: []plot.Series{{Name: "mean", Values: frameMs}, {Name: "p95", Values: frameP95}}}.DrawTo(d.line.grid, in.W, in.H, m)
		d.line.ver++
	}
	d.line.draw(f, in.X, in.Y)
	f.Restore(prev)

	in, prev = chartCard(f, cards[1], "Slowest packages", "over 5s in red")
	if fresh || d.bars.grid == nil {
		d.bars.grid = plot.Bar{Values: pkgTime, Labels: pkgName, Horizontal: true, Thin: true, Guide: true,
			Role: plot.Accent, Roles: []plot.Role{plot.Error, plot.Accent, plot.Accent, plot.Accent, plot.Accent},
			Format: func(v float64) string { return plot.Compact(v) + "s" }}.DrawTo(d.bars.grid, in.W, min(in.H, len(pkgTime)), m)
		d.bars.ver++
	}
	d.bars.draw(f, in.X, in.Y)
	f.Restore(prev)

	in, prev = chartCard(f, cards[2], "Traffic", "rx and tx")
	if fresh || d.mirror.grid == nil {
		d.mirror.grid = plot.Mirror{Up: plot.Series{Name: "rx", Values: d.rx}, Down: plot.Series{Name: "tx", Values: d.tx}, Peaks: true}.DrawTo(d.mirror.grid, in.W, in.H, m)
		d.mirror.ver++
	}
	d.mirror.draw(f, in.X, in.Y)
	f.Restore(prev)

	in, prev = chartCard(f, cards[3], "Languages", "share of lines")
	d.drawShares(f, in, m, fresh)
	f.Restore(prev)

	in, prev = chartCard(f, cards[4], "Commits", "")
	if !in.Empty() {
		d.heatKey(f, cards[4], m, fresh)
	}
	if fresh || d.heat.grid == nil {
		d.heat.grid = plot.Heatmap{Values: commits, RowLabels: days, ColLabels: hours, Wide: true, NoScale: true}.DrawTo(d.heat.grid, in.W, in.H, m)
		d.heat.ver++
	}
	d.heat.draw(f, in.X, in.Y)
	f.Restore(prev)

	in, prev = chartCard(f, cards[5], "Live", "last 24")
	y := in.Y
	lw := min(8, in.W/3)
	for i, row := range [...]struct {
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
	for i, v := range [...]float64{0.62, 0.31} {
		if y+1 >= in.Y+in.H {
			break
		}
		y++
		f.Text(in.X, y, [...]string{"Disk", "Queue"}[i], f.Style(ui.TextMuted, 0), lw)
		if fresh || d.gauges[i] == nil {
			d.gauges[i] = plot.Gauge{Value: v, Role: chart.Role([...]ui.Tone{ui.Warning, ui.Accent}[i])}.DrawTo(d.gauges[i], in.W-lw, 1, m)
		}
		chart.Draw(f, in.X+lw, y, d.gauges[i])
	}
	f.Restore(prev)
}

type moreChartsDemo struct {
	cols, rows, cards                   []cell.Rect
	drawn                               chartKey
	area, bar, hist, radar, tree, world cachedPlot
	treemap                             plot.Treemap
	hvals                               []float64
}

type chartKey struct {
	w, h int
	m    plot.Mode
}

func (d *moreChartsDemo) Update(ui.Event) ui.Action { return ui.Action{} }

func (d *moreChartsDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.cols, d.rows, d.cards = chartGrid(r, d.cols, d.rows, d.cards)
	cards := d.cards
	m := chart.Mode(f)
	if d.hvals == nil {
		for i := range 240 {
			d.hvals = append(d.hvals, 10+20*math.Exp(-float64((i%40-14)*(i%40-14))/60)+float64(i%7))
		}
		d.treemap = plot.TreemapOf([]plot.TreeItem{
			{Label: "app", Children: []plot.TreeItem{{Label: "render", Value: 40}, {Label: "input", Value: 26}}},
			{Label: "daemon", Children: []plot.TreeItem{{Label: "session", Value: 30}, {Label: "cli", Value: 20}}},
			{Label: "vt", Value: 22},
		}, nil)
	}

	key := chartKey{w: r.W, h: r.H, m: m}
	fresh := key != d.drawn
	d.drawn = key

	in, prev := chartCard(f, cards[0], "Memory", "MB")
	if fresh {
		d.area.grid = plot.Line{Fill: true, Axis: in.H >= 4 && in.W >= 16, Series: []plot.Series{{Values: frameP95, Role: plot.Series3}}}.DrawTo(d.area.grid, in.W, in.H, m)
		d.area.ver++
	}
	d.area.draw(f, in.X, in.Y)
	f.Restore(prev)

	in, prev = chartCard(f, cards[1], "Builds", "per day")
	if fresh {
		d.bar.grid = plot.Bar{Values: []float64{12, 18, 9, 22, 15, 6, 4}, Labels: []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}, Axis: in.H >= 4 && in.W >= 16}.DrawTo(d.bar.grid, in.W, in.H, m)
		d.bar.ver++
	}
	d.bar.draw(f, in.X, in.Y)
	f.Restore(prev)

	in, prev = chartCard(f, cards[2], "Latency", "ms")
	if fresh {
		d.hist.grid = plot.Histogram{Values: d.hvals, Bins: 12, Role: plot.Series2}.DrawTo(d.hist.grid, in.W, in.H, m)
		d.hist.ver++
	}
	d.hist.draw(f, in.X, in.Y)
	f.Restore(prev)

	in, prev = chartCard(f, cards[4], "Code size", "lines")
	if fresh {
		d.tree.grid = d.treemap.DrawTo(d.tree.grid, in.W, in.H, m)
		d.tree.ver++
	}
	d.tree.draw(f, in.X, in.Y)
	f.Restore(prev)

	in, prev = chartCard(f, cards[3], "Visitors", "by country")
	if fresh {
		d.world.grid = plot.Map{Values: map[string]float64{"US": 410, "DE": 120, "IN": 90, "BR": 30, "JP": 60, "AE": 25, "AU": 12, "GB": 80}, Log: true}.DrawTo(d.world.grid, in.W, in.H, m)
		d.world.ver++
	}
	d.world.draw(f, in.X, in.Y)
	f.Restore(prev)

	in, prev = chartCard(f, cards[5], "Agents", "five axes")
	if fresh {
		d.radar.grid = plot.Radar{Axes: []string{"speed", "cost", "tools", "context", "recall"},
			Series: []plot.Series{{Name: "a", Values: []float64{4, 2, 3, 5, 3}}, {Name: "b", Values: []float64{2, 4, 5, 2, 4}}}, Max: 5, Rings: 4, Polygon: true}.DrawTo(d.radar.grid, in.W, in.H, m)
		d.radar.ver++
	}
	d.radar.draw(f, in.X, in.Y)
	f.Restore(prev)
}

func (d *chartsDemo) drawShares(f *ui.Frame, in cell.Rect, m plot.Mode, fresh bool) {
	if in.Empty() {
		return
	}
	if fresh || d.shares[0] == nil {
		total := 0.0
		for _, v := range langs {
			total += v
		}
		at := 0.0
		for i, v := range langs {
			d.shares[i] = plot.Span{Start: at, End: at + v, Min: 0, Max: total, Role: plot.SeriesRole(i)}.DrawTo(d.shares[i], in.W, m)
			at += v
		}
	}
	for i := range langs {
		for y := range min(2, in.H) {
			chart.Draw(f, in.X, in.Y+y, d.shares[i])
		}
	}
	y := in.Y + 3
	x := in.X
	for i := range langName {
		if y >= in.Y+in.H {
			break
		}
		label := d.shareLabels[i]
		w := 2 + ui.Width(label)
		if x > in.X && x+w > in.X+in.W {
			x, y = in.X, y+1
			if y >= in.Y+in.H {
				break
			}
		}
		chart.Draw(f, x, y, d.shareSwatch[i])
		f.Text(x+2, y, label, f.Style(ui.TextMuted, 0), in.X+in.W-x-2)
		x += w + 2
	}
}

func (d *chartsDemo) heatKey(f *ui.Frame, card cell.Rect, m plot.Mode, fresh bool) {
	hi := "9"
	end := card.X + card.W - 2
	x := end - ui.Width(hi)
	f.Text(x, card.Y, hi, f.Style(ui.TextFaint, 0), 2)
	if fresh || d.heatLegend == nil {
		d.heatLegend = d.heatLegend.Reset(5, 1)
		for i, r := range [...]plot.Role{plot.Heat1, plot.Heat2, plot.Heat3, plot.Heat4, plot.Heat5} {
			g := "█"
			if m == plot.ASCII {
				g = [...]string{".", ":", "+", "#", "@"}[i]
			}
			d.heatLegend.Text(i, 0, g, r, false)
		}
	}
	x -= 6
	chart.Draw(f, x, card.Y, d.heatLegend)
	f.Text(x-2, card.Y, "0", f.Style(ui.TextFaint, 0), 1)
}
