package app

import (
	"math"
	"strconv"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/ui"
	"tuios.dev/ui/chart"
	"tuios.dev/ui/layout"
)

func init() {
	register(Page{Name: "dashboard", Order: 32, New: newDashDemo})
}

var dashTiles = []chart.Tile{
	{Label: "Requests", Unit: "req/s", Value: "1,553", Delta: "9.7%", Up: true, Tone: ui.Success},
	{Label: "Cache hit rate", Unit: "%", Value: "62.7", Delta: "17.4%", Tone: ui.Danger},
	{Label: "p99 latency", Unit: "ms", Value: "203", Delta: "132%", Up: true, Tone: ui.Danger},
	{Label: "Error rate", Unit: "%", Value: "0.31", Delta: "2.4%", Up: true, Tone: ui.Danger},
}

type dashDemo struct {
	cols      []cell.Rect
	req, hits []float64
	labels    []string
	series    [2]plot.Series
	line      plot.Line
	ml        markedLine
	legend    *plot.Grid
	legendW   int
	plotAt    cell.Rect
	hover     int
	drawn     chartKey
	rowHover  int
	rows      [3]chart.ReadoutRow
	title     string
}

func newDashDemo() Demo {
	d := &dashDemo{}
	for i := range 120 {
		t := float64(i)
		r := 1180 + 160*math.Sin(t/11) + 90*math.Sin(t/4.3) + 3*t
		if i > 100 {
			r += float64(i-100) * 28
		}
		d.req = append(d.req, r)
		d.hits = append(d.hits, r*(0.7+0.08*math.Sin(t/7)))
		d.labels = append(d.labels, clock(14*3600+32*60+50+i/6))
	}
	d.hover = 76
	d.rowHover = -1
	d.series = [2]plot.Series{
		{Name: "Requests", Values: d.req, Role: plot.Series2},
		{Name: "Cache hits", Values: d.hits, Role: plot.Series6},
	}
	return d
}

func thousands(v float64) string {
	s := strconv.Itoa(int(math.Round(v)))
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func clock(s int) string {
	two := func(n int) string { return string([]byte{byte('0' + n/10), byte('0' + n%10)}) }
	return two(s/3600) + ":" + two(s/60%60) + ":" + two(s%60)
}

func (d *dashDemo) Update(ev ui.Event) ui.Action {
	switch {
	case ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Motion:
		p := d.plotAt
		if ev.Mouse.Y >= p.Y && ev.Mouse.Y < p.Y+p.H {
			if i, ok := d.ml.index(ev.Mouse.X - p.X); ok && i != d.hover {
				d.hover = i
				return ui.Action{Kind: ui.Handled}
			}
		}
	case ev.Is("left"):
		d.hover = max(d.hover-1, 0)
	case ev.Is("right"):
		d.hover = min(d.hover+1, len(d.req)-1)
	}
	return ui.Action{}
}

func (d *dashDemo) Draw(f *ui.Frame, r cell.Rect) {
	in := layout.Inset(r, 1, 2, 0, 2)
	d.cols = layout.Grid(cell.Rect{X: in.X, Y: in.Y, W: in.W, H: chart.TileHeight}, 2, 26, len(dashTiles), d.cols)
	for i, c := range d.cols {
		dashTiles[i].Draw(f, cell.Rect{X: c.X, Y: in.Y, W: c.W, H: chart.TileHeight})
	}
	card := cell.Rect{X: in.X, Y: in.Y + chart.TileHeight + 2, W: in.W, H: in.H - chart.TileHeight - 2}
	if card.H < 5 {
		return
	}
	pin, prev := chartCard(f, card, "Edge requests", "per second")
	defer f.Restore(prev)
	m := chart.Mode(f)
	d.line = plot.Line{Fill: true, Fade: true, Axis: pin.H >= 4 && pin.W >= 24, Labels: d.labels, Series: d.series[:]}
	d.plotAt = pin
	if key := (chartKey{pin.W, pin.H, m}); key != d.drawn || d.ml.base == nil {
		d.drawn = key
		d.ml.sync(d.line, pin.W, pin.H, m)
		items := d.line.Legend()
		d.legendW = plot.LegendWidth(items)
		d.legend = d.legend.Reset(d.legendW, 1)
		plot.DrawLegend(d.legend, 0, 0, items, m)
	}
	d.ml.draw(f, pin.X, pin.Y, d.hover, true)
	if d.legendW+24 <= card.W && d.legend != nil {
		chart.Draw(f, card.X+card.W-2-d.legendW, card.Y, d.legend)
	}
	x, ok := d.ml.column(d.hover)
	if !ok || pin.H < 8 {
		return
	}
	i := d.hover
	if d.rowHover != i {
		d.rowHover = i
		d.title = d.labels[i]
		d.rows = [3]chart.ReadoutRow{
			{Role: plot.Series2, Label: "Requests", Value: thousands(d.req[i])},
			{Role: plot.Series6, Label: "Cache hits", Value: thousands(d.hits[i])},
			{Label: "Hit rate", Value: strconv.FormatFloat(d.hits[i]/d.req[i]*100, 'f', 1, 64) + "%", Bold: true},
		}
	}
	w, h := chart.ReadoutSize(d.title, d.rows[:])
	rx := pin.X + x - w - 1
	if rx < pin.X {
		rx = pin.X + x + 2
	}
	if rx+w <= pin.X+pin.W {
		chart.Readout(f, cell.Rect{X: rx, Y: pin.Y + 1, W: w, H: h}, d.title, d.rows[:])
	}
}
