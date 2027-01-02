package loom

import (
	"reflect"
	"slices"
	"strconv"
)

func (s *Surface) syncRows(ptr string) bool {
	boxes := s.byPtr[ptr]
	if len(boxes) == 0 || len(s.motions) > 0 || len(s.ghosts) > 0 || s.exp.Cut() {
		return false
	}
	b := boxes[0]
	if _, each := b.src.Attr("each"); !each {
		if len(boxes) != 1 || b.kind != "list" || !held(b) || formOf(b) != nil {
			return false
		}
		return s.syncList(b)
	}
	p := b.parent
	if p == nil || b.scope == nil || b.src.Type == "form" || !held(b) || formOf(b) != nil {
		return false
	}
	first, n := -1, 0
	for i, k := range p.kids {
		if k.src != b.src {
			continue
		}
		if first < 0 {
			first = i
		}
		if i != first+n || k.scope == nil || k.scope.index != n || k.scope.parent != p.kids[first].scope.parent {
			return false
		}
		n++
	}
	if n != len(boxes) {
		return false
	}
	return s.syncEach(p, first, n)
}

func (s *Surface) syncEach(p *box, first, n int) bool {
	b := p.kids[first]
	node, outer := b.src, b.scope.parent
	elems := s.data(node, "each", s.vars(outer))
	changed, ok := changedRows(elems, n, func(i int) any { return p.kids[first+i].scope.value })
	if !ok || !plainParent(p) && (len(elems) != n || p.kind != listItem) {
		return false
	}
	if !s.exp.Take(len(changed)) {
		return false
	}
	rows, name := outer.place(node.AttrString("each")), aliasOf(node)
	ptr := b.ptr
	for _, i := range changed {
		frame, budget := s.pushBoxBudget()
		sc := outer.row(name, elems[i], i, rows)
		if node.Type != "table" {
			if k := s.str(node, "key", s.vars(sc)); k != "" {
				sc.ident = "k" + k
			}
		}
		s.popBoxBudget(frame, budget)
		if i >= n {
			nb := s.buildOne(node, ptr, sc, p)
			if nb == nil {
				return false
			}
			p.kids = append(p.kids, nil)
			copy(p.kids[first+i+1:], p.kids[first+i:])
			p.kids[first+i] = nb
			continue
		}
		old := p.kids[first+i]
		s.forget(old)
		nb := s.buildOne(node, ptr, sc, p)
		if nb == nil {
			s.byPtr[ptr] = append(s.byPtr[ptr], old)
			return false
		}
		nb.rect, nb.prev = old.rect, old.prev
		p.kids[first+i] = nb
	}
	if len(elems) < n {
		for _, k := range p.kids[first+len(elems) : first+n] {
			s.forget(k)
		}
		p.kids = append(p.kids[:first+len(elems)], p.kids[first+n:]...)
	}
	s.remeasure(p, len(elems) != n)
	return !s.exp.Cut()
}

func (s *Surface) syncList(b *box) bool {
	w, ok := b.w.(*listWidget)
	if !ok || len(w.items) != len(b.kids) {
		return false
	}
	items := s.data(b.src, "items", s.vars(b.scope))
	n := len(b.kids)
	changed, ok := changedRows(items, n, func(i int) any { return b.kids[i].scope.value })
	if !ok {
		return false
	}
	if !s.exp.Take(len(changed)) {
		return false
	}
	rows, name := b.scope.place(b.src.AttrString("items")), aliasOf(b.src)
	frame, budget := s.pushBoxBudget()
	for _, i := range changed {
		g := s.listRow(b, name, items[i], i, rows)
		if i >= n {
			b.kids = append(b.kids, g)
			continue
		}
		old := b.kids[i]
		for _, k := range old.kids {
			s.forget(k)
		}
		g.rect, g.prev, g.ground = old.rect, old.prev, old.ground
		b.kids[i] = g
	}
	s.popBoxBudget(frame, budget)
	for i := len(items); i < n; i++ {
		for _, k := range b.kids[i].kids {
			s.forget(k)
		}
	}
	b.kids = b.kids[:len(items)]
	w.items = items
	s.listCursor(b, w)
	s.remeasure(b, len(items) != n || w.selectable && slices.Contains(changed, w.cursor))
	return !s.exp.Cut()
}

func (s *Surface) listRow(b *box, name string, item any, i int, rows string) *box {
	g := &box{kind: listItem, src: b.src, ptr: b.ptr, key: b.key + "#" + strconv.Itoa(i), base: b.base, parent: b, scope: b.scope.row(name, item, i, rows), dirty: true}
	g.kids = s.buildChildren(b.src, b.ptr, g.scope, g)
	return g
}

func (s *Surface) listCursor(b *box, w *listWidget) {
	w.cursor = 0
	if cur, ok := lookup(s.view.Cursor, b); ok {
		w.cursor, _ = strconv.Atoi(cur)
	}
	w.cursor = clampInt(w.cursor, 0, max(len(w.items)-1, 0))
}

func (s *Surface) remeasure(b *box, dirty bool) {
	b.dirty = b.dirty || dirty
	for ; b != nil; b = b.parent {
		b.mgen = 0
	}
}

func plainParent(p *box) bool {
	switch p.kind {
	case "tml", "row", "col", "grid", "stack", "scroll", "card", "tab":
		return true
	}
	return false
}

func changedRows(elems []any, n int, old func(i int) any) (changed []int, ok bool) {
	if len(elems) == 0 {
		return nil, false
	}
	for i, el := range elems {
		if i < n && sameValue(old(i), el) {
			continue
		}
		changed = append(changed, i)
		if len(changed) > 8 && len(changed) > len(elems)/2 {
			return nil, false
		}
	}
	return changed, true
}

func sameValue(a, b any) bool {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		if reflect.ValueOf(x).Pointer() == reflect.ValueOf(y).Pointer() {
			return true
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !sameValue(v, w) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		if len(x) == 0 || &x[0] == &y[0] {
			return true
		}
		for i := range x {
			if !sameValue(x[i], y[i]) {
				return false
			}
		}
		return true
	case nil, bool, float64, string:
		return a == b
	}
	return false
}

func (s *Surface) refreshView(b *box) bool {
	if s.exp.Cut() {
		return false
	}
	switch w := b.w.(type) {
	case *scrollWidget:
	case *listWidget:
		s.listCursor(b, w)
		w.offset, _ = lookup(s.view.Scroll, b)
	default:
		return false
	}
	b.dirty = true
	return true
}
