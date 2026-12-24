package app

import (
	"math"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/ui"
	"tuios.dev/ui/chart"
	"tuios.dev/ui/token"
)

type markedLine struct {
	base         *plot.Grid
	markGrid     *plot.Grid
	w, h         int
	mode         plot.Mode
	x0           int
	pw, ph       int
	n            int
	lo, hi       float64
	pts          [][]float64
	ver          uint64
	buf          *cell.Buffer
	bufVer       uint64
	bufTheme     *token.Fitted
	bufTab       *cell.Table
	bufGen       uint32
	bufG         token.Ground
	bufS         token.State
	bufBaseStyle uint16
}

func (ml *markedLine) sync(l plot.Line, w, h int, m plot.Mode) {
	ml.ver++
	l.Marked = false
	ml.base = l.DrawTo(ml.base, w, h, m)
	ml.w, ml.h, ml.mode = w, h, m
	ml.n = 0
	for _, s := range l.Series {
		ml.n = max(ml.n, len(s.Values))
	}
	ml.lo, ml.hi = lineRange(l)
	ml.x0, ml.pw, ml.ph = lineFrame(l, w, h)
	if cap(ml.pts) < len(l.Series) {
		ml.pts = make([][]float64, len(l.Series))
	}
	ml.pts = ml.pts[:len(l.Series)]
	for i, s := range l.Series {
		ml.pts[i] = samplePoints(s.Values, ml.pw, ml.pts[i])
	}
}

func (ml *markedLine) index(x int) (int, bool) {
	x -= ml.x0
	if ml.n == 0 || x < 0 || x >= ml.pw {
		return 0, false
	}
	switch {
	case ml.n == 1 || ml.pw == 1:
		return 0, true
	case ml.n <= ml.pw:
		return min(ml.n-1, (x*(ml.n-1)+(ml.pw-1)/2)/(ml.pw-1)), true
	}
	return min(ml.n-1, (x*ml.n+ml.pw-1)/ml.pw), true
}

func (ml *markedLine) colOffset(i int) int {
	switch {
	case ml.n <= 1 || ml.pw <= 1:
		return 0
	case ml.n <= ml.pw:
		return (i*(ml.pw-1) + (ml.n-1)/2) / (ml.n - 1)
	}
	return min(ml.pw-1, i*ml.pw/ml.n)
}

func (ml *markedLine) column(i int) (int, bool) {
	if i < 0 || i >= ml.n || ml.pw <= 0 {
		return 0, false
	}
	return ml.x0 + ml.colOffset(i), true
}

func (ml *markedLine) draw(f *ui.Frame, x, y, mark int, marked bool) {
	if ml.base == nil || ml.base.W <= 0 || ml.base.H <= 0 {
		return
	}
	dst := cell.Rect{X: x, Y: y, W: ml.base.W, H: ml.base.H}
	full := dst.Intersect(f.ClipRect()) == dst
	baseStyle := f.Style(ui.Surface, 0)
	tabGen := f.Buf.Tab.Gen()
	if full && ml.buf != nil && ml.bufVer == ml.ver && ml.bufTheme == f.Theme &&
		ml.bufTab == f.Buf.Tab && ml.bufGen == tabGen && ml.bufG == f.G && ml.bufS == f.S &&
		ml.bufBaseStyle == baseStyle && ml.buf.W == ml.base.W && ml.buf.H == ml.base.H {
		ml.buf.Blit(f.Buf, x, y, cell.Rect{W: ml.buf.W, H: ml.buf.H})
	} else {
		chart.Draw(f, x, y, ml.base)
		if full {
			if ml.buf == nil || ml.bufTab != f.Buf.Tab {
				ml.buf = cell.NewBuffer(ml.base.W, ml.base.H, f.Buf.Tab)
				ml.bufTab = f.Buf.Tab
			} else if ml.buf.W != ml.base.W || ml.buf.H != ml.base.H {
				ml.buf.Resize(ml.base.W, ml.base.H)
			}
			f.Buf.Blit(ml.buf, 0, 0, dst)
			ml.bufVer, ml.bufTheme, ml.bufGen = ml.ver, f.Theme, tabGen
			ml.bufG, ml.bufS, ml.bufBaseStyle = f.G, f.S, baseStyle
		}
	}
	if !marked || mark < 0 || mark >= ml.n || ml.pw <= 0 || ml.ph <= 0 {
		return
	}
	col := ml.colOffset(mark)
	gx := ml.x0 + col
	if gx < 0 || gx >= ml.base.W {
		return
	}
	ml.markGrid = ml.markGrid.Reset(1, ml.ph)
	hair := "│"
	dot := "●"
	if ml.mode == plot.ASCII {
		hair = "|"
		dot = "o"
	}
	for row := range ml.ph {
		c := ml.base.At(gx, row)
		if c.Text == "" && c.Bg == plot.None {
			ml.markGrid.Cells[row] = plot.Cell{Text: hair, Width: 1, Role: plot.Mute}
		} else {
			ml.markGrid.Cells[row] = c
		}
	}
	span := ml.hi - ml.lo
	for _, pts := range ml.pts {
		if col >= len(pts) {
			continue
		}
		v := pts[col]
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		u := 0.0
		if span > 0 {
			u = min(max((v-ml.lo)/span, 0), 1)
		}
		units := int(math.Round(u * float64(ml.ph*8)))
		row := ml.ph - 1 - max(units-1, 0)/8
		if row < 0 {
			row = 0
		}
		if row >= ml.ph {
			continue
		}
		c := ml.markGrid.Cells[row]
		bg := c.Bg
		if bg == plot.None && c.Text != "" && c.Text != " " && c.Role != plot.Mute {
			bg = c.Role
		}
		ml.markGrid.Cells[row] = plot.Cell{Text: dot, Width: 1, Role: plot.Fg, Bg: bg}
	}
	chart.Draw(f, x+gx, y, ml.markGrid)
}

func lineFrame(l plot.Line, w, h int) (x0, pw, ph int) {
	if !l.Axis {
		return 0, w, h
	}
	c0, ok := l.Column(w, h, 0)
	if !ok {
		return 0, w, h
	}
	if c0 == 0 {
		return 0, w, h
	}
	rows := h - 1
	if len(l.Labels) > 0 {
		rows--
	}
	if rows < 2 {
		return 0, w, h
	}
	return c0, w - c0, rows
}

func lineRange(l plot.Line) (lo, hi float64) {
	if (l.Min != 0 || l.Max != 0) && !math.IsNaN(l.Min) && !math.IsInf(l.Min, 0) &&
		!math.IsNaN(l.Max) && !math.IsInf(l.Max, 0) && l.Max > l.Min {
		return l.Min, l.Max
	}
	first := true
	for _, s := range l.Series {
		for _, v := range s.Values {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			if first {
				lo, hi, first = v, v, false
			} else {
				lo = min(lo, v)
				hi = max(hi, v)
			}
		}
	}
	if first {
		return 0, 1
	}
	if l.Fill {
		lo = min(lo, 0)
	}
	if hi == lo {
		lo, hi = lo-1, hi+1
	}
	if l.Axis {
		lo, hi = niceLineRange(lo, hi, 4)
	}
	return lo, hi
}

func niceLineRange(lo, hi float64, n int) (float64, float64) {
	span := hi - lo
	if span <= 0 || n < 1 {
		return lo, hi
	}
	raw := span / float64(n)
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	step := 10 * mag
	for _, m := range [...]float64{1, 2, 5, 10} {
		if raw <= m*mag {
			step = m * mag
			break
		}
	}
	return math.Floor(lo/step) * step, math.Ceil(hi/step) * step
}

func samplePoints(vals []float64, n int, dst []float64) []float64 {
	if n <= 0 {
		return dst[:0]
	}
	if len(vals) > n {
		return plot.Downsample(vals, n)
	}
	if cap(dst) < n {
		dst = make([]float64, n)
	}
	out := dst[:n]
	if len(vals) == 0 {
		for i := range out {
			out[i] = math.NaN()
		}
		return out
	}
	if len(vals) == 1 || n == 1 {
		out[0] = vals[0]
		return out
	}
	for x := range out {
		t := float64(x) * float64(len(vals)-1) / float64(n-1)
		i := int(t)
		frac := t - float64(i)
		switch {
		case i >= len(vals)-1:
			out[x] = vals[len(vals)-1]
		case frac == 0:
			out[x] = vals[i]
		default:
			out[x] = vals[i] + (vals[i+1]-vals[i])*frac
		}
	}
	return out
}
