package plot

import (
	"math"
)

// Series is one line of a Line chart.
type Series struct {
	Name   string
	Values []float64 // evenly spaced; a missing value breaks the line
	Role   Role      // SeriesRole(i) when empty
}

// Line is a line chart, or an area chart when Fill is set. The values of
// each series are evenly spaced across the width.
type Line struct {
	Series []Series
	Fill   bool // fill below the line: an area chart
	// Axis draws tick labels at the left, a base line, and the first,
	// middle and last of Labels under it.
	Axis bool
	// Labels name the x positions, one per value of the longest series.
	Labels []string
	// Min and Max fix the range. Both 0 means a round range around the
	// values, with 0 included for an area.
	Min, Max float64
	Format   func(float64) string
	// Thick draws each braille line two dots tall, so a line on a small
	// chart reads as one stroke rather than loose dots.
	Thick bool
}

var asciiMarks = [...]string{"*", "+", "o", "x", "%", "@"}

func (l Line) rng() (lo, hi float64, ok bool) {
	if (l.Min != 0 || l.Max != 0) && finite(l.Min) && finite(l.Max) && l.Max > l.Min {
		return l.Min, l.Max, true
	}
	all := make([][]float64, len(l.Series))
	for i, s := range l.Series {
		all[i] = s.Values
	}
	lo, hi, ok = extent(all...)
	if !ok {
		return 0, 0, false
	}
	if l.Fill {
		lo = math.Min(lo, 0)
	}
	if hi == lo {
		lo, hi = lo-1, hi+1
	}
	if l.Axis {
		lo, hi = niceRange(lo, hi, 4)
	}
	return lo, hi, true
}

// Legend returns the series names and roles, for a legend the host draws
// beside the title: the series Draw draws, at most 64.
func (l Line) Legend() []LegendItem {
	var out []LegendItem
	for i, s := range l.Series[:min(len(l.Series), maxSeries)] {
		if s.Name != "" {
			out = append(out, LegendItem{Label: s.Name, Role: l.seriesRole(i)})
		}
	}
	return out
}

const maxSeries = 64

// Draw draws the chart into a w by h grid.
func (l Line) Draw(w, h int, m Mode) *Grid { return l.DrawTo(nil, w, h, m) }

// DrawTo is Draw into g, which it resizes and clears, so a host that draws
// every frame reuses one grid. A nil g makes a new one.
func (l Line) DrawTo(g *Grid, w, h int, m Mode) *Grid {
	if len(l.Series) > maxSeries {
		l.Series = l.Series[:maxSeries]
	}
	g = g.Reset(w, h)
	if g.W == 0 || g.H == 0 {
		return g
	}
	lo, hi, ok := l.rng()
	if !ok {
		return g
	}
	a := axisFrame{pw: g.W, ph: g.H}
	if l.Axis {
		n := 0
		for _, sr := range l.Series {
			n = max(n, len(sr.Values))
		}
		labels := xLabels(l.Labels, n)
		a = drawAxes(g, lo, hi, l.Format, labels, m)
	}
	if a.pw <= 0 || a.ph <= 0 {
		return g
	}
	p := a.sub()
	switch {
	case l.Fill && m != ASCII:
		l.area(p, lo, hi)
	case m == Braille:
		l.braille(p, lo, hi)
	default:
		l.columns(p, lo, hi, m)
	}
	a.paste(g, p)
	return g
}

func (l Line) area(g *Grid, lo, hi float64) {
	for s := range l.Series {
		pts := points(l.Series[s].Values, g.W)
		role := l.seriesRole(s)
		for x, v := range pts {
			if !finite(v) {
				continue
			}
			units := int(math.Round(unit(v, lo, hi) * float64(g.H*8)))
			for r := 0; r < g.H; r++ {
				lv := units - r*8
				switch {
				case lv >= 8:
					g.set(x, g.H-1-r, "█", role)
				case lv > 0:
					g.set(x, g.H-1-r, eighthsUp[lv], role)
				}
			}
		}
	}
}

func points(vals []float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	if len(vals) == 0 || n == 0 {
		return out
	}
	if len(vals) > n {
		for _, v := range vals {
			if !finite(v) {
				return buckets(vals, n)
			}
		}
		return Downsample(vals, n)
	}
	if len(vals) == 1 || n == 1 {
		out[0] = vals[0]
		return out
	}
	for x := range out {
		t := float64(x) * float64(len(vals)-1) / float64(n-1)
		i := int(t)
		f := t - float64(i)
		switch {
		case i >= len(vals)-1:
			out[x] = vals[len(vals)-1]
		case f == 0:
			out[x] = vals[i]
		case finite(vals[i]) && finite(vals[i+1]):
			out[x] = vals[i] + (vals[i+1]-vals[i])*f
		}
	}
	return out
}

func (l Line) braille(g *Grid, lo, hi float64) {
	dw, dh := g.W*2, g.H*4
	dots := make([]uint8, g.W*g.H)
	owner := make([]int16, g.W*g.H)
	for i := range owner {
		owner[i] = -1
	}
	setDot := func(x, y, s int) {
		if x < 0 || y < 0 || x >= dw || y >= dh {
			return
		}
		cx, cy := x/2, y/4
		dots[cy*g.W+cx] |= brailleBit(x%2, y%4)
		owner[cy*g.W+cx] = int16(s)
	}
	for s := range l.Series {
		pts := points(l.Series[s].Values, dw)
		prevX, prevY := -1, 0
		for x, v := range pts {
			if !finite(v) {
				prevX = -1
				continue
			}
			y := dh - 1 - int(math.Round(unit(v, lo, hi)*float64(dh-1)))
			stroke := func(px, py int) {
				setDot(px, py, s)
				if l.Thick {
					setDot(px, py+1, s)
				}
			}
			if prevX >= 0 {
				line(prevX, prevY, x, y, stroke)
			} else {
				stroke(x, y)
			}
			if l.Fill {
				from := x
				if prevX >= 0 {
					from = prevX
				}
				for fx := from; fx <= x; fx++ {
					fy := y
					if prevX >= 0 && x != prevX {
						fy = prevY + (y-prevY)*(fx-prevX)/(x-prevX)
					}
					for yy := fy; yy < dh; yy++ {
						setDot(fx, yy, s)
					}
				}
			}
			prevX, prevY = x, y
		}
	}
	for i, d := range dots {
		if d != 0 {
			g.Cells[i] = Cell{Text: string(rune(0x2800 + int(d))), Width: 1, Role: l.seriesRole(int(owner[i]))}
		}
	}
}

func brailleBit(x, y int) uint8 {
	if y == 3 {
		return [2]uint8{0x40, 0x80}[x]
	}
	return uint8(1) << uint(y+3*x)
}

func line(x0, y0, x1, y1 int, plot func(x, y int)) {
	dx, dy := abs(x1-x0), -abs(y1-y0)
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	e := dx + dy
	for range 1 << 16 {
		plot(x0, y0)
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * e
		if e2 >= dy {
			e += dy
			x0 += sx
		}
		if e2 <= dx {
			e += dx
			y0 += sy
		}
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (l Line) columns(g *Grid, lo, hi float64, m Mode) {
	for s := range l.Series {
		pts := points(l.Series[s].Values, g.W)
		role := l.seriesRole(s)
		for x, v := range pts {
			if !finite(v) {
				continue
			}
			units := int(math.Round(unit(v, lo, hi) * float64(g.H*8-1)))
			row := g.H - 1 - units/8
			lv := units%8 + 1
			if m == ASCII {
				mark := asciiMarks[s%len(asciiMarks)]
				g.set(x, row, mark, role)
				if l.Fill {
					for y := row + 1; y < g.H; y++ {
						g.set(x, y, ":", role)
					}
				}
				continue
			}
			g.set(x, row, eighthsUp[lv], role)
			if l.Fill {
				for y := row + 1; y < g.H; y++ {
					g.set(x, y, "█", role)
				}
			}
		}
	}
}

func (l Line) seriesRole(i int) Role {
	if r := l.Series[i].Role; r != None {
		return r
	}
	return SeriesRole(i)
}
