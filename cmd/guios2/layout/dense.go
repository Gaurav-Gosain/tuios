package layout

import (
	"math"
	"slices"
)

const (
	PageBar           = 34
	ThinHeader        = 21
	FullHeaderAt      = 170
	verticalPadding   = 2 * 18
	borderAndRounding = 6
)

// Fit keeps the split tree whenever the smallest tile can show three rows.
// A crowded tree gets a temporary grid. Its page follows keyboard focus.
// The panes that float stay where they are, over the grid.
func Fit(in Input, r Result, line float32) Result {
	if in.Arrange != nil && (r.Strip != nil || r.Floats == len(r.Order)) {
		return r
	}
	over := r.Order[len(r.Order)-r.Floats:]
	in.Panes = slices.DeleteFunc(slices.Clone(in.Panes), func(id string) bool { return slices.Contains(over, id) })
	if in.Zoomed != "" || len(in.Panes) < 2 || in.W <= 0 || in.H <= 0 {
		return r
	}
	rowHeight := float32(math.Ceil(float64(max(line, 18)) * 1.37))
	minH := ThinHeader + verticalPadding + borderAndRounding + 3*rowHeight
	if minH+ThinHeader > FullHeaderAt {
		minH += ThinHeader
	}
	const minW = 156
	crowded := false
	for id, b := range r.Rects {
		if slices.Contains(over, id) {
			continue
		}
		if b.H < minH || b.W < minW {
			crowded = true
			break
		}
	}
	if !crowded {
		return r
	}
	g := in.Gap
	w, h := in.W-2*in.Outer+g, in.H-2*in.Outer+g
	cols := max(1, int(w/(minW+g)))
	rows := max(1, int(h/(minH+g)))
	n := len(in.Panes)
	if cols*rows < n {
		h -= PageBar
		rows = max(1, int(h/(minH+g)))
	}
	count := min(n, rows*cols)
	start := max(0, slices.Index(in.Panes, in.Focus)) / count * count
	end := min(n, start+count)
	out := Result{Rects: map[string]Rect{}, Order: in.Panes[start:end]}
	if count < n {
		out.PageSize = count
		out.First = start
	}
	count = end - start
	best := math.MaxFloat64
	limit := min(cols, count)
	for c := 1; c <= limit; c++ {
		nr := (count + c - 1) / c
		if nr > rows {
			continue
		}
		aspect := float64(w / float32(c) / (h / float32(nr)))
		score := math.Abs(math.Log(aspect/1.75)) + 0.1*float64(nr*c-count)
		if score < best {
			best = score
			cols = c
		}
	}
	rows = (count + cols - 1) / cols
	dy := h / float32(rows)
	for i, id := range out.Order {
		row := i / cols
		dx := w / float32(min(cols, count-row*cols))
		out.Rects[id] = Rect{X: in.Outer + float32(i%cols)*dx, Y: in.Outer + float32(row)*dy, W: dx - g, H: dy - g}
	}
	for _, id := range over {
		out.Rects[id] = r.Rects[id]
	}
	out.Order, out.Floats = append(out.Order, over...), len(over)
	return out
}
