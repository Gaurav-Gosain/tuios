package tmlview

import (
	"fmt"
	"math"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"tuios.dev/loom"
	"tuios.dev/plot"
	"tuios.dev/tml"
)

const (
	fsCaption = 11
	pieMax    = 12
	seriesMax = 12
	mapPitch  = 3
)

func (r *draw) chartColor(role plot.Role, def func() s.Color) s.Color {
	base, k := role.Faded()
	var col s.Color
	switch base {
	case plot.None:
		col = def()
	case plot.Heat1, plot.Heat2, plot.Heat3, plot.Heat4, plot.Heat5:
		step := float32(base[len(base)-1]-'1') / 4
		col = theme.Fill().Mix(theme.Accent(), 0.16+0.84*step)
	case plot.Track:
		col = track()
	default:
		col = r.role(string(base), def)()
	}
	if k > 0 {
		col = col.Mix(theme.Fill(), 0.2*float32(k))
	}
	return col
}

func track() s.Color { return theme.Fill().Mix(theme.Text(), 0.09) }

func measure(p *ui.Painter, text string, size float32) float32 {
	return p.ShapeText(text, s.Of(s.FontSize(size)), 0).Width
}

func label(p *ui.Painter, x, y float32, text string, size float32, col s.Color, align float32) float32 {
	w := measure(p, text, size)
	p.RichText(x-w*align, y, 0, ui.Span{Text: text, Style: s.Of(s.FontSize(size), s.TextColor(col))})
	return w
}

func span(text string, size float32, col s.Color) ui.Span {
	return ui.Span{Text: text, Style: s.Of(s.FontSize(size), s.TextColor(col))}
}

func valueRange(withZero bool, vals ...[]float64) (lo, hi float64, ok bool) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, vs := range vals {
		for _, v := range vs {
			if finite(v) {
				lo, hi, ok = min(lo, v), max(hi, v), true
			}
		}
	}
	if !ok {
		return 0, 0, false
	}
	if withZero {
		lo, hi = min(lo, 0), max(hi, 0)
	}
	if hi == lo {
		hi = lo + 1
	}
	return lo, hi, true
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

type pointer struct {
	x, y float32
	over bool
}

func hover(e ui.Element) *pointer {
	pt := &pointer{}
	e.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerMove {
			pt.x, pt.y, pt.over = ev.X, ev.Y, true
			e.Repaint()
		}
	}).OnHover(func(in bool) {
		pt.over = in
		e.Repaint()
	})
	return pt
}

func (r *draw) truthyAttr(n *tml.Node, attr string, vars map[string]any) bool {
	x, ok := r.value(n, attr, vars)
	return ok && tml.Truthy(x)
}

func (r *draw) chart(n *tml.Node, ptr string, vars map[string]any) {
	title := r.str(n, "title", vars)
	role := plot.Role(r.str(n, "role", vars))
	switch n.Type {
	case "sparkline":
		r.sparkline(n, vars, title, role)
		return
	case "gauge":
		r.gauge(n, vars, title, role)
		return
	case "map":
		r.worldMap(n, ptr, vars, title)
		return
	}
	var legend []plot.LegendItem
	var body func(ui.Element)
	rows := 6
	switch n.Type {
	case "bar":
		data := r.data(n, "data", vars)
		vals := loom.ChartValues(data, n.AttrString("y"))
		labels := loom.ChartLabels(data, n.AttrString("x"))
		roles, keys := loom.ChartRowRoles(data)
		legend = keys
		horiz := n.AttrString("dir") == "h"
		if horiz {
			rows = max(len(vals), 1)
		}
		body = func(e ui.Element) { r.barChart(e, vals, labels, roles, role, horiz) }
	case "line", "area":
		data := r.data(n, "data", vars)
		var series []plot.Series
		fields := strings.Split(n.AttrString("y"), ",")
		if len(fields) > seriesMax {
			fields = fields[:seriesMax]
		}
		for i, f := range fields {
			f = strings.TrimSpace(f)
			sr := plot.Series{Name: f, Values: loom.ChartValues(data, f), Role: plot.SeriesRole(i)}
			if i == 0 && role != "" {
				sr.Role = role
			}
			series = append(series, sr)
		}
		if len(series) > 1 {
			for _, sr := range series {
				legend = append(legend, plot.LegendItem{Label: sr.Name, Role: sr.Role})
			}
		}
		labels := loom.ChartLabels(data, n.AttrString("x"))
		axis := n.Type == "area" || r.truthyAttr(n, "axis", vars)
		body = func(e ui.Element) { r.lineChart(e, series, labels, n.Type == "area", axis) }
	case "histogram":
		vals := loom.ChartValues(r.data(n, "values", vars), "")
		bins := int(r.num(n, "bins", vars, 0))
		rows = 5
		body = func(e ui.Element) { r.histogram(e, vals, bins, role) }
	case "heatmap":
		grid, rowL, colL := loom.ChartGrid(r.data(n, "data", vars), n.AttrString("x"), n.AttrString("y"), n.AttrString("v"))
		rows = len(rowL) + 2
		body = func(e ui.Element) { r.heatmap(e, grid, rowL, colL) }
	case "pie":
		data := r.data(n, "data", vars)
		vals := loom.ChartValues(data, n.AttrString("v"))
		labels := loom.ChartLabels(data, n.AttrString("label"))
		rows = 7
		body = func(e ui.Element) { r.pie(e, vals, labels, n.AttrString("style") == "donut") }
	}
	r.box(ui.Column(), n, vars, s.Gap(6), s.Width(s.Fill)).Children(func() {
		if title != "" || len(legend) > 0 {
			ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(s.Semibold), s.TextColor(theme.Text3), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				r.legend(legend)
			})
		}
		e := ui.Box().Style(s.Width(s.Fill), s.Height(float32(rows)*cellH))
		if _, set := n.Attr("h"); set {
			e.Style(s.Grow(1), s.MinHeight(cellH))
		}
		e.Label(cmpOr(title, n.Type+" chart"))
		body(e)
	})
}

func (r *draw) legend(items []plot.LegendItem) {
	for _, it := range items {
		ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(func() s.Color { return r.chartColor(it.Role, theme.Accent) }))
			ui.Text(it.Label).Style(s.FontSize(fsSmall), s.TextColor(theme.Text3), s.SingleLine(true))
		})
	}
}

func (r *draw) yAxis(p *ui.Painter, b ui.Rect, lo, hi float64, format func(float64) string) float32 {
	labels := []float64{hi, (lo + hi) / 2, lo}
	w := float32(0)
	for _, v := range labels {
		w = max(w, measure(p, format(v), fsCaption))
	}
	gap := w + 8
	for i, v := range labels {
		y := b.Y + b.H*float32(i)/2
		p.Fill(ui.Rect{X: b.X + gap, Y: y, W: b.W - gap, H: 1}, theme.Line().Alpha(0.6), 0)
		label(p, b.X+w, y-fsCaption*0.65, format(v), fsCaption, theme.Text4(), 1)
	}
	return gap
}

func (r *draw) barChart(e ui.Element, vals []float64, labels []string, roles []plot.Role, role plot.Role, horiz bool) {
	pt := hover(e)
	colorOf := func(i int) s.Color {
		if i < len(roles) && roles[i] != plot.None {
			return r.chartColor(roles[i], theme.Accent)
		}
		return r.chartColor(role, theme.Accent)
	}
	name := func(i int) string {
		if i < len(labels) {
			return labels[i]
		}
		return ""
	}
	e.Draw(func(p *ui.Painter, b ui.Rect) {
		lo, hi, ok := valueRange(true, vals)
		if !ok || len(vals) == 0 {
			return
		}
		if horiz {
			lw, vw := float32(0), float32(0)
			for i, v := range vals {
				lw = max(lw, measure(p, name(i), fsSmall))
				vw = max(vw, measure(p, plot.Compact(v), fsSmall))
			}
			lw = min(lw, b.W/3)
			rowH := b.H / float32(len(vals))
			tr := ui.Rect{X: b.X + lw + 10, W: max(b.W-lw-vw-20, 1)}
			for i, v := range vals {
				y := b.Y + rowH*float32(i)
				hot := pt.over && pt.y >= y-b.Y && pt.y < y-b.Y+rowH
				p.Clip(ui.Rect{X: b.X, Y: y, W: lw, H: rowH}, 0, func() {
					label(p, b.X, y+(rowH-fsSmall*1.3)/2, name(i), fsSmall, theme.Text3(), 0)
				})
				bh := min(rowH*0.5, 10)
				by := y + (rowH-bh)/2
				p.Fill(ui.Rect{X: tr.X, Y: by, W: tr.W, H: bh}, track(), bh/2)
				if finite(v) && v > lo {
					col := colorOf(i)
					if hot {
						col = col.Mix(theme.Text(), 0.15)
					}
					p.Fill(ui.Rect{X: tr.X, Y: by, W: max(tr.W*float32((v-lo)/(hi-lo)), bh), H: bh}, col, bh/2)
				}
				label(p, tr.X+tr.W+10, y+(rowH-fsSmall*1.3)/2, plot.Compact(v), fsSmall, theme.Text(), 0)
			}
			return
		}
		labelH := float32(fsSmall * 1.6)
		pr := ui.Rect{X: b.X, Y: b.Y + fsCaption, W: b.W, H: b.H - labelH - fsCaption}
		if b.H >= 4*cellH && b.W >= 16*cellW {
			gap := r.yAxis(p, pr, lo, hi, plot.Compact)
			pr.X += gap
			pr.W -= gap
		}
		slot := pr.W / float32(len(vals))
		zeroY := pr.Y + pr.H*float32(hi/(hi-lo))
		for i, v := range vals {
			x := pr.X + slot*float32(i)
			hot := pt.over && pt.x >= x-b.X && pt.x < x-b.X+slot
			bw := max(min(slot*0.62, 48), 1)
			bx := x + (slot-bw)/2
			if finite(v) {
				h := pr.H * float32(math.Abs(v)/(hi-lo))
				y := zeroY - h
				if v < 0 {
					y = zeroY
				}
				col := colorOf(i)
				if hot {
					col = col.Mix(theme.Text(), 0.15)
				}
				p.Fill(ui.Rect{X: bx, Y: y, W: bw, H: max(h, 1)}, col, min(3, bw/2))
				txt := plot.Compact(v)
				if measure(p, txt, fsCaption) <= slot-2 || hot {
					ty := y - fsCaption*1.35
					if v < 0 {
						ty = y + h + 2
					}
					tc := theme.Text3()
					if hot {
						tc = theme.Text()
					}
					label(p, x+slot/2, ty, txt, fsCaption, tc, 0.5)
				}
			}
			if l := name(i); l != "" {
				p.Clip(ui.Rect{X: x, Y: b.Y + b.H - labelH, W: slot, H: labelH}, 0, func() {
					label(p, x+slot/2, b.Y+b.H-labelH+3, l, fsSmall, theme.Text3(), 0.5)
				})
			}
		}
		p.Fill(ui.Rect{X: pr.X, Y: zeroY, W: pr.W, H: 1}, theme.Text4().Alpha(0.5), 0)
	})
}

func (r *draw) lineChart(e ui.Element, series []plot.Series, labels []string, fill, axis bool) {
	pt := hover(e)
	n := 0
	var all [][]float64
	for _, sr := range series {
		n = max(n, len(sr.Values))
		all = append(all, sr.Values)
	}
	e.Draw(func(p *ui.Painter, b ui.Rect) {
		lo, hi, ok := valueRange(fill, all...)
		if !ok || n == 0 {
			return
		}
		pr := b
		if axis {
			pr.H -= fsSmall * 1.6
			gap := r.yAxis(p, pr, lo, hi, plot.Compact)
			pr.X += gap
			pr.W -= gap
			if len(labels) > 0 {
				ly := pr.Y + pr.H + 4
				label(p, pr.X, ly, labels[0], fsCaption, theme.Text4(), 0)
				if len(labels) > 2 {
					label(p, pr.X+pr.W/2, ly, labels[len(labels)/2], fsCaption, theme.Text4(), 0.5)
				}
				if len(labels) > 1 {
					label(p, pr.X+pr.W, ly, labels[len(labels)-1], fsCaption, theme.Text4(), 1)
				}
			}
		}
		px := func(i int) float32 {
			if n == 1 {
				return pr.X + pr.W/2
			}
			return pr.X + pr.W*float32(i)/float32(n-1)
		}
		py := func(v float64) float32 { return pr.Y + pr.H*float32((hi-v)/(hi-lo)) }
		base := py(max(lo, min(0, hi)))
		for _, sr := range series {
			col := r.chartColor(sr.Role, theme.Accent)
			var runs [][][2]float32
			var cur [][2]float32
			for i, v := range sr.Values {
				if !finite(v) {
					if len(cur) > 0 {
						runs, cur = append(runs, cur), nil
					}
					continue
				}
				cur = append(cur, [2]float32{px(i), py(v)})
			}
			if len(cur) > 0 {
				runs = append(runs, cur)
			}
			for _, run := range runs {
				if fill && len(run) > 1 {
					area := new(ui.Path).MoveTo(run[0][0], base)
					for _, q := range run {
						area.LineTo(q[0], q[1])
					}
					area.LineTo(run[len(run)-1][0], base).Close()
					p.FillPathGradient(area, ui.LinearGradient{From: col.Alpha(0.32), To: col.Alpha(0.04), Angle: 180})
				}
				if len(run) == 1 {
					p.FillPath(new(ui.Path).Circle(run[0][0], run[0][1], 2), col)
					continue
				}
				p.StrokePolyline(run, 1.75, col)
			}
		}
		if !pt.over || pt.x < pr.X-b.X || pt.x > pr.X-b.X+pr.W {
			return
		}
		i := 0
		if n > 1 {
			i = max(0, min(n-1, int(math.Round(float64((pt.x-(pr.X-b.X))/pr.W*float32(n-1))))))
		}
		x := px(i)
		p.Fill(ui.Rect{X: x, Y: pr.Y, W: 1, H: pr.H}, theme.Text4().Alpha(0.6), 0)
		var lines []ui.Span
		if i < len(labels) && labels[i] != "" {
			lines = append(lines, span(labels[i], fsSmall, theme.Text3()))
		}
		for _, sr := range series {
			if i >= len(sr.Values) || !finite(sr.Values[i]) {
				continue
			}
			p.FillPath(new(ui.Path).Circle(x, py(sr.Values[i]), 3.5), r.chartColor(sr.Role, theme.Accent))
			text := plot.Compact(sr.Values[i])
			if len(series) > 1 {
				text = sr.Name + " " + text
			}
			lines = append(lines, span(text, fsSmall, theme.Text()))
		}
		for k := range lines[:max(len(lines)-1, 0)] {
			lines[k].Text += "\n"
		}
		tip(p, b, x, pr.Y, lines)
	})
}

func tip(p *ui.Painter, b ui.Rect, x, y float32, spans []ui.Span) {
	if len(spans) == 0 {
		return
	}
	w := float32(0)
	h := float32(0)
	for _, sp := range spans {
		l := p.ShapeText(strings.TrimSuffix(sp.Text, "\n"), s.Of(s.FontSize(fsSmall)), 0)
		w, h = max(w, l.Width), h+l.Height
	}
	box := ui.Rect{X: x + 10, Y: y, W: w + 16, H: h + 10}
	if box.X+box.W > b.X+b.W {
		box.X = x - 10 - box.W
	}
	p.Fill(box, theme.Raised(), 6)
	p.Border(box, theme.Line2(), 1, 6)
	p.RichText(box.X+8, box.Y+5, 0, spans...)
}

func (r *draw) histogram(e ui.Element, vals []float64, bins int, role plot.Role) {
	pt := hover(e)
	e.Draw(func(p *ui.Painter, b ui.Rect) {
		k := bins
		if k <= 0 {
			k = min(20, max(1, int(b.W/cellW)/2))
		}
		counts, lo, hi := plot.Histogram{Values: vals}.Counts(k)
		if counts == nil {
			return
		}
		top := 0.0
		for _, c := range counts {
			top = max(top, c)
		}
		if top == 0 {
			return
		}
		pr := b
		pr.H -= fsSmall * 1.6
		gap := r.yAxis(p, pr, 0, top, func(v float64) string { return plot.Compact(math.Round(v)) })
		pr.X += gap
		pr.W -= gap
		colW := pr.W / float32(len(counts))
		col := r.chartColor(role, theme.Accent)
		var tips []ui.Span
		tipX := float32(0)
		for i, c := range counts {
			h := pr.H * float32(c/top)
			x := pr.X + colW*float32(i)
			f := col
			if pt.over && pt.x >= x-b.X && pt.x < x-b.X+colW {
				f = col.Mix(theme.Text(), 0.15)
				w := (hi - lo) / float64(len(counts))
				tipX = x + colW/2
				tips = []ui.Span{span(plot.Compact(lo+w*float64(i))+" to "+plot.Compact(lo+w*float64(i+1))+"\n", fsSmall, theme.Text3()), span(plot.Compact(c), fsSmall, theme.Text())}
			}
			if c > 0 {
				p.Fill(ui.Rect{X: x + 0.5, Y: pr.Y + pr.H - max(h, 1), W: max(colW-1, 1), H: max(h, 1)}, f, min(2, colW/3))
			}
		}
		ly := pr.Y + pr.H + 4
		label(p, pr.X, ly, plot.Compact(lo), fsCaption, theme.Text4(), 0)
		label(p, pr.X+pr.W, ly, plot.Compact(hi), fsCaption, theme.Text4(), 1)
		tip(p, b, tipX, pr.Y, tips)
	})
}

func (r *draw) heatmap(e ui.Element, grid [][]float64, rowL, colL []string) {
	pt := hover(e)
	e.Draw(func(p *ui.Painter, b ui.Rect) {
		if len(grid) == 0 || len(colL) == 0 {
			return
		}
		lo, hi, ok := valueRange(false, grid...)
		if !ok {
			return
		}
		lw := float32(0)
		for _, l := range rowL {
			lw = max(lw, measure(p, l, fsSmall))
		}
		lw = min(lw+10, b.W/3)
		labelH := float32(fsSmall * 1.6)
		cell := ui.Rect{W: (b.W - lw) / float32(len(colL)), H: (b.H - labelH) / float32(len(rowL))}
		var tips []ui.Span
		var tipAt [2]float32
		for y, row := range grid {
			cy := b.Y + cell.H*float32(y)
			p.Clip(ui.Rect{X: b.X, Y: cy, W: lw - 6, H: cell.H}, 0, func() {
				label(p, b.X, cy+(cell.H-fsSmall*1.3)/2, rowL[y], fsSmall, theme.Text3(), 0)
			})
			for x, v := range row {
				cx := b.X + lw + cell.W*float32(x)
				box := ui.Rect{X: cx + 1, Y: cy + 1, W: max(cell.W-2, 1), H: max(cell.H-2, 1)}
				if !finite(v) {
					p.Border(box, theme.Line(), 1, 3)
					continue
				}
				step := min(4, int((v-lo)/(hi-lo)*5))
				p.Fill(box, r.chartColor(plot.Role(fmt.Sprintf("heat%d", step+1)), theme.Accent), 3)
				if pt.over && pt.x >= cx-b.X && pt.x < cx-b.X+cell.W && pt.y >= cy-b.Y && pt.y < cy-b.Y+cell.H {
					p.Border(box, theme.Text(), 1.5, 3)
					tips, tipAt = []ui.Span{span(rowL[y]+", "+colL[x]+"\n", fsSmall, theme.Text3()), span(plot.Compact(v), fsSmall, theme.Text())}, [2]float32{cx + cell.W, cy}
				}
			}
		}
		ly := b.Y + b.H - labelH + 3
		fits := true
		for _, l := range colL {
			if measure(p, l, fsCaption) > cell.W-4 {
				fits = false
				break
			}
		}
		for x, l := range colL {
			switch {
			case fits:
				label(p, b.X+lw+cell.W*(float32(x)+0.5), ly, l, fsCaption, theme.Text4(), 0.5)
			case x == 0:
				label(p, b.X+lw, ly, l, fsCaption, theme.Text4(), 0)
			case x == len(colL)-1:
				label(p, b.X+b.W, ly, l, fsCaption, theme.Text4(), 1)
			}
		}
		tip(p, b, tipAt[0], tipAt[1], tips)
	})
}

func (r *draw) pie(e ui.Element, vals []float64, labels []string, donut bool) {
	legend := plot.Pie{Values: vals, Labels: labels}.Legend()
	shares := make([]float64, 0, min(len(vals), pieMax))
	total := 0.0
	for i, v := range vals {
		if !finite(v) || v < 0 {
			v = 0
		}
		total += v
		if i < pieMax {
			shares = append(shares, v)
		} else {
			shares[pieMax-1] += v
		}
	}
	e.Children(func() {
		ui.Row().Style(s.Gap(20), s.Align(s.Center), s.Height(7*cellH)).Children(func() {
			ui.Box().Style(s.Width(7*cellH), s.Height(7*cellH), s.NoShrink(true)).Draw(func(p *ui.Painter, b ui.Rect) {
				cx, cy, rad := b.X+b.W/2, b.Y+b.H/2, b.H/2-2
				if total <= 0 {
					p.FillPath(new(ui.Path).Circle(cx, cy, rad), track())
					return
				}
				inner := float32(0)
				if donut {
					inner = rad * 0.58
				}
				at := -math.Pi / 2
				for i, v := range shares {
					if v <= 0 {
						continue
					}
					sweep := v / total * 2 * math.Pi
					role := plot.SeriesRole(i)
					if i < len(legend) {
						role = legend[i].Role
					}
					p.FillPath(arc(cx, cy, rad, inner, at, at+sweep), r.chartColor(role, theme.Accent))
					at += sweep
				}
				if len(shares) > 1 {
					at = -math.Pi / 2
					for _, v := range shares {
						if v <= 0 {
							continue
						}
						sn, co := math.Sincos(at)
						edge := new(ui.Path).MoveTo(cx+inner*float32(co), cy+inner*float32(sn)).LineTo(cx+(rad+1)*float32(co), cy+(rad+1)*float32(sn)).Cap(ui.ButtCap)
						p.StrokePath(edge, 2, theme.Pane())
						at += v / total * 2 * math.Pi
					}
				}
			})
			ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(0)).Children(func() {
				for _, it := range legend {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Box().Style(s.Width(9), s.Height(9), s.Radius(2), s.NoShrink(true), s.Background(func() s.Color { return r.chartColor(it.Role, theme.Accent) }))
						ui.Text(it.Label).Style(s.FontSize(fsSmall), s.TextColor(theme.Text), s.SingleLine(true), s.MinWidth(0))
					})
				}
			})
		})
	})
}

func arc(cx, cy, rad, inner float32, a0, a1 float64) *ui.Path {
	steps := max(2, int(math.Ceil((a1-a0)/(math.Pi/48))))
	at := func(rr float32, a float64) (float32, float32) {
		sn, co := math.Sincos(a)
		return cx + rr*float32(co), cy + rr*float32(sn)
	}
	path := new(ui.Path)
	if inner > 0 {
		path.MoveTo(at(inner, a0))
	} else {
		path.MoveTo(cx, cy)
	}
	for i := 0; i <= steps; i++ {
		path.LineTo(at(rad, a0+(a1-a0)*float64(i)/float64(steps)))
	}
	if inner > 0 {
		for i := steps; i >= 0; i-- {
			path.LineTo(at(inner, a0+(a1-a0)*float64(i)/float64(steps)))
		}
	}
	return path.Close()
}

func (r *draw) sparkline(n *tml.Node, vars map[string]any, title string, role plot.Role) {
	vals := loom.ChartValues(r.data(n, "values", vars), "")
	last := ""
	for _, v := range slices.Backward(vals) {
		if finite(v) {
			last = plot.Compact(v)
			break
		}
	}
	r.box(ui.Row(), n, vars, s.Gap(8), s.Align(s.Center)).Children(func() {
		if title != "" {
			ui.Text(title).Style(s.FontSize(fsSmall), s.TextColor(theme.Text3), s.SingleLine(true), s.NoShrink(true))
		}
		w := max(float32(len(vals))*cellW, 48)
		ui.Box().Style(s.Width(w), s.Height(cellH), s.Shrink(1), s.MinWidth(24)).Draw(func(p *ui.Painter, b ui.Rect) {
			lo, hi, ok := valueRange(false, vals)
			if !ok {
				return
			}
			col := r.chartColor(role, theme.Accent)
			b = ui.Rect{X: b.X + 1, Y: b.Y + 3, W: b.W - 2, H: b.H - 6}
			var run [][2]float32
			var end [2]float32
			flush := func() {
				if len(run) > 1 {
					p.StrokePolyline(run, 1.5, col)
				}
				run = run[:0]
			}
			for i, v := range vals {
				if !finite(v) {
					flush()
					continue
				}
				end = [2]float32{b.X + b.W*float32(i)/float32(max(len(vals)-1, 1)), b.Y + b.H*float32((hi-v)/(hi-lo))}
				run = append(run, end)
			}
			flush()
			p.FillPath(new(ui.Path).Circle(end[0], end[1], 2.25), col)
		})
		if last != "" {
			ui.Text(last).Style(s.FontSize(fsSmall), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		}
	})
}

func (r *draw) gauge(n *tml.Node, vars map[string]any, title string, role plot.Role) {
	value := r.num(n, "value", vars, math.NaN())
	top := r.num(n, "max", vars, 100)
	frac := math.NaN()
	if finite(value) && top > 0 {
		frac = min(max(value/top, 0), 1)
	}
	r.box(ui.Column(), n, vars, s.Gap(4), s.Width(s.Fill)).Children(func() {
		if title != "" {
			ui.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(s.Semibold), s.TextColor(theme.Text3), s.SingleLine(true))
		}
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			if l := r.str(n, "label", vars); l != "" {
				ui.Text(l).Style(s.FontSize(fsSmall), s.TextColor(theme.Text3), s.SingleLine(true), s.NoShrink(true))
			}
			ui.Box().Style(s.Height(8), s.Grow(1), s.MinWidth(40)).Draw(func(p *ui.Painter, b ui.Rect) {
				p.Fill(b, track(), 4)
				if !math.IsNaN(frac) {
					p.Fill(ui.Rect{X: b.X, Y: b.Y, W: max(b.W*float32(frac), 8), H: b.H}, r.chartColor(role, theme.Accent), 4)
				}
			})
			share := "-"
			if !math.IsNaN(frac) {
				share = plot.Percent(frac)
			}
			ui.Text(share).Style(s.FontSize(fsSmall), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		})
	})
}

func (r *draw) worldMap(n *tml.Node, ptr string, vars map[string]any, title string) {
	data := r.data(n, "data", vars)
	vals := loom.ChartValues(data, n.AttrString("y"))
	keys := loom.ChartLabels(data, n.AttrString("x"))
	codes := map[string]float64{}
	for i, k := range keys {
		code := strings.ToUpper(strings.TrimSpace(k))
		if len(code) != 2 || i >= len(vals) || !finite(vals[i]) {
			continue
		}
		codes[code] = vals[i]
	}
	mp := plot.Map{Values: codes, Log: r.truthyAttr(n, "log", vars), Aspect: 2}
	if unit := r.str(n, "unit", vars); unit != "" {
		mp.Format = func(v float64) string { return unit + plot.Compact(v) }
	}
	view, _ := r.vars["view"].(map[string]any)
	w, _ := view["width"].(float64)
	cols := min(max(int((float32(w)*cellW-28)/mapPitch), 1), 600)
	_, rows := mp.Fit(cols, cols, plot.Blocks)
	key := fieldKey(n, ptr) + fmt.Sprint(cols, mp.Log, codes)
	grid, ok := r.v.maps[key]
	if !ok {
		grid = mp.Draw(cols, rows, plot.Blocks)
		r.v.maps = map[string]*plot.Grid{key: grid}
	}
	r.box(ui.Column(), n, vars, s.Gap(8), s.Width(s.Fill)).Children(func() {
		if title != "" {
			ui.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(s.Semibold), s.TextColor(theme.Text3), s.SingleLine(true))
		}
		ui.Box().Style(s.Width(s.Fill), s.Height(float32(rows)*2*mapPitch), s.Overflow(s.Clip)).Label(cmpOr(title, "Map")).Draw(func(p *ui.Painter, b ui.Rect) {
			x0 := b.X + (b.W-float32(grid.W)*mapPitch)/2
			dot := func(x, y, half int, role plot.Role) {
				if role == plot.None {
					return
				}
				p.Fill(ui.Rect{X: x0 + float32(x)*mapPitch, Y: b.Y + float32(y*2+half)*mapPitch, W: mapPitch - 0.6, H: mapPitch - 0.6}, r.chartColor(role, theme.Line), 0.8)
			}
			for y := range grid.H {
				for x := range grid.W {
					cell := grid.At(x, y)
					switch cell.Text {
					case "▀":
						dot(x, y, 0, cell.Role)
						dot(x, y, 1, cell.Bg)
					case "▄":
						dot(x, y, 1, cell.Role)
					}
				}
			}
		})
		if items := mp.Legend(plot.Blocks); len(items) > 0 {
			ui.Row().Style(s.Gap(14), s.Justify(s.Center), s.Width(s.Fill)).Children(func() { r.legend(items) })
		}
	})
}
