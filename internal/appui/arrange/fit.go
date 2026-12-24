package arrange

import "slices"

// Fit makes t fit box, for a screen that is smaller than the one it was made
// on. A layout with room for all its panes stays as it is. If not, the panes go
// into a grid, focus and the panes that wait for the person first, and the ones
// without room come back as hidden.
func Fit(t *Tree, focus string, box Rect, waits func(pane string) bool) (fit *Tree, hidden []string) {
	leaves := t.Leaves()
	if len(leaves) == 0 || t.roomy(box) {
		return t, nil
	}
	cols := max(1, int((box.W+Gap)/(MinW+Gap)))
	rows := max(1, int((box.H+Gap)/(MinH+Gap)))
	if len(leaves) <= cols*rows {
		return grid(leaves, cols, box), nil
	}
	first := func(p string) bool { return p == focus || waits(p) }
	order := slices.Clone(leaves)
	slices.SortStableFunc(order, func(x, y string) int { return rank(y, focus, first) - rank(x, focus, first) })
	shown := order[:cols*rows]
	return grid(shown, cols, box), slices.DeleteFunc(leaves, func(p string) bool { return slices.Contains(shown, p) })
}

func rank(p, focus string, first func(string) bool) int {
	switch {
	case p == focus:
		return 2
	case first(p):
		return 1
	}
	return 0
}

func (t *Tree) roomy(box Rect) bool {
	for _, r := range t.Frames(box) {
		if r.W < MinW || r.H < MinH {
			return t.leaf()
		}
	}
	return true
}

// grid puts the panes in rows of cols, and gives those of a row the same width
// and the rows the same height.
func grid(panes []string, cols int, box Rect) *Tree {
	var rows []*Tree
	for part := range slices.Chunk(panes, cols) {
		var row []*Tree
		for _, p := range part {
			row = append(row, &Tree{Pane: p})
		}
		rows = append(rows, join(row, true, box.W))
	}
	return join(rows, false, box.H)
}

// join splits room between ts, with a gap after each one but the last.
func join(ts []*Tree, row bool, room float32) *Tree {
	if len(ts) == 1 {
		return ts[0]
	}
	n := float32(len(ts))
	one := (room - (n-1)*Gap) / n
	return &Tree{Row: row, Ratio: float64(one / (room - Gap)), A: ts[0], B: join(ts[1:], row, room-Gap-one)}
}

// With is t with a pane at its right end, as wide as the others there. A pane
// that is in t already changes nothing.
func (t *Tree) With(pane string) *Tree {
	n := len(t.Leaves())
	switch {
	case n == 0:
		return &Tree{Pane: pane}
	case slices.Contains(t.Leaves(), pane):
		return t
	}
	return &Tree{Row: true, Ratio: float64(n) / float64(n+1), A: t, B: &Tree{Pane: pane}}
}
