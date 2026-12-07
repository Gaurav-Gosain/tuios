package loom

import (
	"strconv"
	"strings"
)

// Debug returns the layout of the last Render as text: one line per box,
// indented two spaces per level, with its kind, its id after a #, its place
// as x,y and its size as wxh. A box that show hides ends in "hidden", and a
// box its row dropped for collapse ends in "collapsed". A box inside a
// hidden or dropped box is left out. Debug returns "" before the first
// Render.
//
// The rects are in the surface's cells. A box partly outside a scroll or a
// clipped parent has its visible part only, and one wholly outside is 0x0.
func (s *Surface) Debug() string {
	if s.root == nil || s.root.pgen == 0 {
		return ""
	}
	var b strings.Builder
	s.debugBox(&b, s.root, 0)
	return b.String()
}

func (s *Surface) debugBox(b *strings.Builder, x *box, depth int) {
	for range depth {
		b.WriteString("  ")
	}
	b.WriteString(x.kind)
	if id := x.src.ID(); id != "" {
		b.WriteByte('#')
		b.WriteString(id)
	}
	r := x.rect
	b.WriteByte(' ')
	b.WriteString(strconv.Itoa(r.Min.X))
	b.WriteByte(',')
	b.WriteString(strconv.Itoa(r.Min.Y))
	b.WriteByte(' ')
	b.WriteString(strconv.Itoa(r.Dx()))
	b.WriteByte('x')
	b.WriteString(strconv.Itoa(r.Dy()))
	switch {
	case x.hidden:
		b.WriteString(" hidden")
	case x.collapsed:
		b.WriteString(" collapsed")
	}
	b.WriteByte('\n')
	if x.hidden || x.collapsed {
		return
	}
	for _, k := range x.kids {
		if k.pgen == s.gen {
			s.debugBox(b, k, depth+1)
		}
	}
}

// Rect returns the cells the node with this id took in the last Render.
// With several such nodes, as inside each, it returns the first in document
// order. ok is false when no node with the id was laid out, such as before
// the first Render. An empty rect means the node took no cells: its row
// dropped it for collapse, or it is outside its scroll's view.
func (s *Surface) Rect(id string) (r Rect, ok bool) {
	if s.root == nil || id == "" {
		return Rect{}, false
	}
	var find func(x *box) *box
	find = func(x *box) *box {
		if x.pgen != s.gen {
			return nil
		}
		if x.src.ID() == id {
			return x
		}
		for _, k := range x.kids {
			if f := find(k); f != nil {
				return f
			}
		}
		return nil
	}
	if f := find(s.root); f != nil {
		return f.rect, true
	}
	return Rect{}, false
}
