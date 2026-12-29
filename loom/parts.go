package loom

import (
	"image"
	"reflect"
)

// Part is one node of the document where the last Render placed it.
type Part struct {
	// Pointer is the JSON Pointer of the node, "" for the root.
	Pointer string
	// Kind is the component type, such as bar.
	Kind string
	// Rect is the visible part of the node's place, and Full the whole place.
	Rect, Full Rect
	// Depth counts the parts around it.
	Depth int
	// Copy is 0 for the first box of a node, and counts the boxes that each
	// or a list repeats.
	Copy int
}

// Parts returns the nodes the last Render placed, a parent before its
// children. A node with no visible cell, such as one in a closed tab, is
// not in it. A design tool uses it to find where a node is.
func (s *Surface) Parts() []Part {
	if s.root == nil {
		return nil
	}
	seen := map[string]int{}
	var out []Part
	var walk func(b *box, clip Rect, depth int)
	walk = func(b *box, clip Rect, depth int) {
		if b.collapsed {
			return
		}
		full := b.rect
		at := full.Intersect(clip)
		if b.kind != listItem && b.kind != "page" && (b == s.root || !at.Empty()) {
			out = append(out, Part{Pointer: b.ptr, Kind: b.kind, Rect: at, Full: full, Depth: depth, Copy: seen[b.ptr]})
			seen[b.ptr]++
			depth++
		}
		if b.hidden {
			return
		}
		if w, ok := b.w.(*cardWidget); ok && w.folded {
			return
		}
		in := clip.Intersect(viewport(b))
		for _, k := range b.kids {
			walk(k, in, depth)
		}
	}
	walk(s.root, rect(0, 0, s.w, s.h), 0)
	return out
}

// TableCellAt returns the zero-based source row and field under a cell of
// the last Render. It excludes headers and the space between columns.
func (s *Surface) TableCellAt(x, y int) (int, string, bool) {
	if s == nil || s.root == nil {
		return 0, "", false
	}
	path := s.hit(s.root, image.Pt(x, y), nil)
	if len(path) == 0 {
		return 0, "", false
	}
	w, ok := path[len(path)-1].w.(*tableWidget)
	if !ok || y < w.bodyTop {
		return 0, "", false
	}
	i, c := w.offset+y-w.bodyTop, w.colAt(x)
	if i >= len(w.rows) || c < 0 || x >= w.xs[c]+w.widths[c] {
		return 0, "", false
	}
	field := w.cols[c].field
	if w.source == nil {
		return i, field, true
	}
	row, ok := w.rows[i].(map[string]any)
	if ok {
		for j, v := range w.source {
			if m, ok := v.(map[string]any); ok && reflect.ValueOf(m).Pointer() == reflect.ValueOf(row).Pointer() {
				return j, field, true
			}
		}
	}
	return 0, "", false
}

// PartAt returns the innermost node at a cell of the last Render, and false
// outside the surface.
func (s *Surface) PartAt(x, y int) (Part, bool) {
	var found Part
	ok := false
	for _, p := range s.Parts() {
		if (image.Point{X: x, Y: y}).In(p.Rect) && (!ok || p.Depth >= found.Depth) {
			found, ok = p, true
		}
	}
	return found, ok
}
