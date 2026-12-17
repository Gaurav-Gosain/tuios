// Package layout splits a rect into slots. Row and Column place items side
// by side with a gap. Each item has a least size, an optional cap, a share
// of the room left over and a priority. When the items do not fit, the
// lowest priority drops first and the rest solve again, so a screen keeps
// what matters at any size and nothing overlaps.
package layout

import "tuios.dev/cell"

// Item is one slot of a Row or a Column.
type Item struct {
	// Min is the least size the item draws in. It drops rather than shrink
	// below it.
	Min int
	// Max caps the size. Zero means no cap.
	Max int
	// Grow is the share of the room left over that the item takes. Zero
	// keeps it at Min.
	Grow int
	// Priority orders what drops when the items do not fit: the lowest goes
	// first, and among equals the last one.
	Priority int
}

// Row places items left to right in r, gap cells apart, and returns one
// rect per item in out. A dropped item gets an empty rect. Pass a reused
// out to solve without allocating.
func Row(r cell.Rect, gap int, items []Item, out []cell.Rect) []cell.Rect {
	out = out[:0]
	var sizes [maxItems]int
	n := solve(r.W, gap, items, sizes[:])
	x := r.X
	for i := range items {
		if i >= n || sizes[i] == 0 {
			out = append(out, cell.Rect{})
			continue
		}
		out = append(out, cell.Rect{X: x, Y: r.Y, W: sizes[i], H: r.H})
		x += sizes[i] + gap
	}
	return out
}

// Column places items top to bottom in r, gap rows apart, like Row.
func Column(r cell.Rect, gap int, items []Item, out []cell.Rect) []cell.Rect {
	out = out[:0]
	var sizes [maxItems]int
	n := solve(r.H, gap, items, sizes[:])
	y := r.Y
	for i := range items {
		if i >= n || sizes[i] == 0 {
			out = append(out, cell.Rect{})
			continue
		}
		out = append(out, cell.Rect{X: r.X, Y: y, W: r.W, H: sizes[i]})
		y += sizes[i] + gap
	}
	return out
}

// Fits reports whether every item fits in size cells at its Min, gap cells
// apart.
func Fits(size, gap int, items []Item) bool {
	need := 0
	for i, it := range items {
		if i > 0 {
			need += gap
		}
		need += max(it.Min, 1)
	}
	return need <= size
}

// Grid splits r into equal columns gap cells apart: as many as fit at
// minW cells each, at most maxN, and at least one.
func Grid(r cell.Rect, gap, minW, maxN int, out []cell.Rect) []cell.Rect {
	out = out[:0]
	n := max(min((r.W+gap)/max(minW+gap, 1), maxN), 1)
	w := (r.W - gap*(n-1)) / n
	x := r.X
	for i := range n {
		cw := w
		if i == n-1 {
			cw = r.X + r.W - x
		}
		out = append(out, cell.Rect{X: x, Y: r.Y, W: cw, H: r.H})
		x += w + gap
	}
	return out
}

// Pack places boxes of the given heights into cols, top down and gap rows
// apart, in order. Each box goes to the column with the most room left
// that still holds it. A box that fits nowhere drops and gets an empty
// rect, so put the boxes that matter most first.
func Pack(cols []cell.Rect, gap int, heights []int, out []cell.Rect) []cell.Rect {
	out = out[:0]
	var used [maxItems]int
	n := min(len(cols), maxItems)
	for _, h := range heights {
		best := -1
		for c := range n {
			room := cols[c].H - used[c]
			if used[c] > 0 {
				room -= gap
			}
			if h <= room && (best < 0 || used[c] < used[best]) {
				best = c
			}
		}
		if best < 0 || h <= 0 {
			out = append(out, cell.Rect{})
			continue
		}
		y := cols[best].Y + used[best]
		if used[best] > 0 {
			y += gap
		}
		out = append(out, cell.Rect{X: cols[best].X, Y: y, W: cols[best].W, H: h})
		used[best] = y + h - cols[best].Y
	}
	return out
}

// Inset shrinks r by the given cells on each side.
func Inset(r cell.Rect, top, right, bottom, left int) cell.Rect {
	r.X += left
	r.Y += top
	r.W = max(r.W-left-right, 0)
	r.H = max(r.H-top-bottom, 0)
	return r
}

const maxItems = 32

func solve(size, gap int, items []Item, sizes []int) int {
	n := min(len(items), maxItems)
	var keep [maxItems]bool
	need, kept := 0, 0
	for i := range n {
		keep[i] = true
		need += max(items[i].Min, 1)
		kept++
	}
	need += gap * max(kept-1, 0)
	for need > size && kept > 0 {
		drop := -1
		for i := range n {
			if keep[i] && (drop < 0 || items[i].Priority <= items[drop].Priority) {
				drop = i
			}
		}
		keep[drop] = false
		need -= max(items[drop].Min, 1)
		kept--
		if kept > 0 {
			need -= gap
		}
	}
	for i := range n {
		sizes[i] = 0
		if keep[i] {
			sizes[i] = max(items[i].Min, 1)
		}
	}
	left := size - need
	for left > 0 {
		weight := 0
		for i := range n {
			if keep[i] && items[i].Grow > 0 && (items[i].Max == 0 || sizes[i] < items[i].Max) {
				weight += items[i].Grow
			}
		}
		if weight == 0 {
			break
		}
		given := 0
		for i := range n {
			it := items[i]
			if !keep[i] || it.Grow == 0 || (it.Max != 0 && sizes[i] >= it.Max) {
				continue
			}
			add := max(left*it.Grow/weight, 1)
			if it.Max != 0 {
				add = min(add, it.Max-sizes[i])
			}
			add = min(add, left-given)
			sizes[i] += add
			given += add
			if given == left {
				break
			}
		}
		if given == 0 {
			break
		}
		left -= given
	}
	return n
}
