package agentchart

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/plot"

	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

const (
	narrow   = 56
	maxLines = 6
	ratio    = 10
)

type page struct{ *plot.Grid }

// Draw draws the chart w cells wide, as high as it needs. The grid holds only
// names of colors, and nothing on the ground, so every client can paint it in
// its own theme. Each name and each value is in it as text. It has at most
// rows bars or small charts, and cut says that it leaves some out for that.
func (c *Chart) Draw(w, rows int, ascii bool) (g *plot.Grid, cut bool) {
	mode, dot := plot.Braille, "●"
	if ascii {
		mode, dot = plot.ASCII, "*"
	}
	w = max(w, 1)
	p := page{plot.NewGrid(w, 0)}
	if c.Title != "" {
		p.say(c.Title+"\n", plot.Fg, true)
	}
	form, says := c.shape(w), slices.Clip(c.Notes)
	joined := form == Line || form == Columns && c.Stacked
	switch {
	case form == Line:
		c.line(p, mode)
		if c.Log {
			says = append(says, "The scale is logarithmic.")
		}
	case joined:
		if c.columns(p, c.Series, plot.Series1, mode) {
			says = append(says, "The thinnest parts of a column may not show.")
		}
	case form == Sparks || form == Columns:
		if len(c.Series) > 1 {
			says = append(says, "Each series has its own scale.")
		}
	case form == Summary:
		says = append(says, "The call has no points. These are the lowest, the last and the highest value.")
		fallthrough
	default:
		cut = c.bars(p, rows, mode)
		rows = 0
	}
	for i, head := range c.heads(w) {
		if i >= rows {
			cut = cut || rows > 0
			break
		}
		if joined && ascii {
			dot = mark(i)
		}
		if joined == (i == 0) {
			p.say("", plot.Dim, false)
		}
		at := len(p.Cells)
		p.say(dot+" "+head, plot.Fg, false)
		role, vals := plot.SeriesRole(i), c.Series[i].Values
		p.Cells[at].Role = role
		if form == Sparks {
			p.put(plot.Sparkline{Values: c.spread(vals, w, false), Role: role}.Draw(w, 1, mode))
		} else if !joined {
			c.columns(p, c.Series[i:i+1], role, mode)
		}
	}
	if form != Line {
		says = append(says, c.events()...)
	}
	if c.Skipped > 0 {
		says = append(says, plural.CountAs(c.Skipped, "cell is not a number the chart can show.", "cells are not numbers the chart can show."))
	}
	if len(says) > 0 {
		p.say("\n"+strings.Join(says, "\n"), plot.Dim, false)
	}
	return p.Grid, cut
}

func (p page) put(g *plot.Grid) {
	p.Cells = append(p.Cells, g.Cells...)
	p.H += g.H
}

func (p page) say(s string, role plot.Role, bold bool) {
	lines := strings.Split(ansi.Wrap(s, p.W, ""), "\n")
	g := plot.NewGrid(p.W, len(lines))
	for y, l := range lines {
		g.Text(0, y, l, role, bold)
	}
	p.put(g)
}

func (s Series) span() (lo, hi, last float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, v := range s.Values {
		if v != nil {
			lo, hi, last = min(lo, *v), max(hi, *v), *v
		}
	}
	return lo, hi, last
}

func (c *Chart) shape(w int) string {
	form, least, low, high := c.Form, 0.0, math.Inf(1), 0.0
	if form != Line && form != Columns {
		return form
	}
	for _, s := range c.Series {
		lo, hi, _ := s.span()
		least, high = min(least, lo), max(high, hi)
		if hi > 0 {
			low = min(low, hi)
		}
	}
	if least < 0 || len(c.X) > w/2 {
		form = Line
	}
	if len(c.Series) > maxLines || form == Line && !c.Log && low*ratio < high {
		form = Sparks
	}
	return form
}

func (c *Chart) heads(w int) []string {
	out := make([]string, len(c.Series))
	nw, vw := 0, 0
	for range 2 {
		for i, s := range c.Series {
			lo, hi, last := s.span()
			vals := [...]string{c.Write(last), c.Write(lo), c.Write(hi)}
			out[i] = fmt.Sprintf("%-*s   last %*s   min %*s   max %*s", nw, s.Name, vw, vals[0], vw, vals[1], vw, vals[2])
			if w >= narrow {
				nw, vw = max(nw, ansi.StringWidth(s.Name)), max(vw, len(vals[0]), len(vals[1]), len(vals[2]))
			}
		}
	}
	return out
}

func (c *Chart) bars(p page, rows int, mode plot.Mode) (cut bool) {
	b := plot.Bar{Horizontal: true, Thin: true, ShowValues: true, Above: p.W < narrow}
	for i, x := range c.X {
		for k, s := range c.Series {
			v, label := s.Values[i], x
			if c.Form == Share && v != nil {
				b.Max, b.Guide = b.Max+*v, true
			}
			if len(b.Values) >= rows {
				cut = true
				continue
			}
			if len(c.Series) > 1 {
				label += ": " + s.Name
			}
			y := math.NaN()
			if v != nil {
				y = *v
			}
			b.Values, b.Labels, b.Roles = append(b.Values, y), append(b.Labels, label), append(b.Roles, plot.SeriesRole(k))
			b.Above = b.Above || ansi.StringWidth(label) > p.W/2
		}
	}
	b.Format = func(v float64) string {
		if math.IsNaN(v) {
			return "no value"
		}
		if b.Guide {
			return fmt.Sprintf("%s %6s", c.Write(v), plot.Percent(v/b.Max))
		}
		return c.Write(v)
	}
	h := len(b.Values)
	if b.Above {
		h = h*3 - 1
	}
	g := b.Draw(p.W, h, mode)
	for i := range g.Cells {
		if at := &g.Cells[i]; at.Text == "▄" || at.Text == "▖" {
			at.Text = "▆"
		}
	}
	p.put(g)
	return cut
}

func (c *Chart) slot(i, n int) int {
	if c.At == nil {
		return i * (n - 1) / max(len(c.X)-1, 1)
	}
	return c.moment(c.At[i], n)
}

func (c *Chart) moment(ms int64, n int) int {
	return int((ms - c.At[0]) * int64(n-1) / max(c.At[len(c.At)-1]-c.At[0], 1))
}

func (c *Chart) events() []string {
	if len(c.Marks) == 0 {
		return nil
	}
	at := []int64{c.At[0]}
	for _, m := range c.Marks {
		at = append(at, m.At)
	}
	names := timeLabels(append(at, c.At[len(c.At)-1]))[1:len(at)]
	for i, m := range c.Marks {
		if m.Label != "" {
			names[i] += ": " + m.Label
		}
	}
	return names
}

func (c *Chart) spread(vals []*float64, n int, log bool) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	last, from := -1, 0.0
	for i, v := range vals {
		if v == nil {
			last = -1
			continue
		}
		at, y := c.slot(i, n), *v
		if log {
			y = math.Log10(y)
		}
		if at != last || y > out[at] {
			out[at] = y
		}
		for k := last + 1; last >= 0 && k < at; k++ {
			out[k] = from + (y-from)*float64(k-last)/float64(at-last)
		}
		last, from = at, y
	}
	return out
}

func mark(i int) string { return "*+ox%@"[i%6 : i%6+1] }

func (p page) seat(x int, name string) int {
	n := ansi.StringWidth(name)
	return max(min(x-n/2, p.W-n), 0)
}

func (p page) under(xs []int, names []string) (row string) {
	free, last := 0, len(xs)-1
	end := p.seat(xs[last], names[last])
	for i, name := range names {
		x, next := p.seat(xs[i], name), ansi.StringWidth(name)+2
		if i == last || x >= free && x+next <= end {
			row += fmt.Sprintf("%*s%s", x-ansi.StringWidth(row), "", name)
			free = x + next
		}
	}
	p.say(row, plot.Dim, false)
	return row
}

func corner(g *plot.Grid) int {
	x := 0
	for g.At(x, g.H-1).Text == "" && x < g.W {
		x++
	}
	return x + 1
}

func (c *Chart) columns(p page, parts []Series, role plot.Role, mode plot.Mode) (thin bool) {
	n, high, least := len(c.X), 10, math.Inf(1)
	if len(parts) > 1 {
		high = 14
	}
	b := plot.Bar{Values: make([]float64, n), Role: role, ShowValues: n*5 <= p.W}
	for i := range b.Values {
		sum := math.NaN()
		for _, s := range parts {
			if v := s.Values[i]; v != nil {
				if math.IsNaN(sum) {
					sum = 0
				}
				if sum += *v; *v > 0 {
					least = min(least, *v)
				}
				b.Max = max(b.Max, sum)
			}
		}
		b.Values[i] = sum
	}
	b.Axis = !b.ShowValues
	g, from, base := b.Draw(p.W, high, mode), 0, high-1
	if b.Axis {
		from, base = corner(g), base-1
	}
	left, step, size := b.Columns(p.W - from)
	xs := make([]int, n)
	for i := range xs {
		x := from + left + i*step
		xs[i] = x + size/2
		tall := 0
		for tall <= base && g.At(x, base-tall).Role == role {
			tall++
		}
		sum, k := 0.0, -1
		for y := 0; y < tall && len(parts) > 1; y++ {
			for k < len(parts)-1 && sum*float64(tall) <= (float64(y)+0.5)*b.Values[i] {
				k++
				if v := parts[k].Values[i]; v != nil {
					sum += *v
				}
			}
			row := g.Cells[(base-y)*g.W+x:]
			for j := range size {
				row[j].Role = plot.SeriesRole(k)
				if mode == plot.ASCII {
					row[j].Text = mark(k)
				}
			}
		}
	}
	p.put(g)
	p.under(xs, c.X)
	return least*float64(high-2) < b.Max
}

func (c *Chart) line(p page, mode plot.Mode) {
	w, n, from, dots := p.W, p.W, 0, 2
	l := plot.Line{Axis: true}
	if c.Log {
		l.Format = func(v float64) string { return plot.Compact(math.Pow(10, v)) }
	}
	bar := "│"
	if mode == plot.ASCII {
		bar, dots = "|", 1
	}
	var g *plot.Grid
	for range 2 {
		l.Series = nil
		for i, s := range c.Series {
			l.Series = append(l.Series, plot.Series{Values: c.spread(s.Values, n, c.Log), Role: plot.SeriesRole(i)})
		}
		g = l.Draw(w, 12, mode)
		from = corner(g)
		n = max((w-from)*dots, len(c.X))
	}
	xs, events := make([]int, len(c.X)), make([]int, len(c.Marks))
	for i := range xs {
		xs[i] = from + c.slot(i, n)*(w-from)/n
	}
	for i, m := range c.Marks {
		x := from + c.moment(m.At, n)*(w-from)/n
		events[i] = x
		for y := range g.H - 1 {
			if g.At(x, y).Text == "" {
				g.Text(x, y, bar, plot.Mute, false)
			}
		}
	}
	p.put(g)
	row := p.under(xs, c.X) + " "
	for i, name := range c.events() {
		if day, label, _ := strings.Cut(name, ": "); strings.Contains(row, day+" ") {
			name = label
		}
		if name != "" {
			p.under(events[i:i+1], []string{name})
		}
	}
}
