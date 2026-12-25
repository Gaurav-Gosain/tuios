package editor

import (
	"image"
	"slices"
	"strconv"
	"strings"

	"tuios.dev/loom"
	"tuios.dev/tml"
)

type unit struct {
	ptr, in string
	kind    string
	r       loom.Rect
	framed  bool
	made    int
	all     int
}

type flow struct {
	ptr, kind string
	r         loom.Rect
	kids      []kid
	n         int
	page      bool
	card      string
}

type kid struct {
	i    int
	ptr  string
	r    loom.Rect
	unit bool
}

type slot struct {
	parent string
	index  int
	wrap   string
	line   loom.Rect
	box    bool
	cols   int
}

type scene struct {
	size  loom.Rect
	units []unit
	flows []flow
	rects map[string]loom.Rect
	made  int
}

func isLayout(kind string) bool {
	switch kind {
	case "tml", "row", "col", "grid", "scroll", "form", "tab", "stack", "split":
		return true
	}
	return false
}

func childPtr(ptr string, i int) string { return ptr + "/children/" + strconv.Itoa(i) }

func parentOf(ptr string) (string, int) {
	cut := strings.LastIndex(ptr, "/children/")
	if cut < 0 {
		return "", 0
	}
	i, _ := strconv.Atoi(ptr[cut+len("/children/"):])
	return ptr[:cut], i
}

func inside(ptr, outer string) bool { return ptr == outer || strings.HasPrefix(ptr, outer+"/") }

func seen(n *tml.Node) []int {
	var out []int
	for i, c := range n.Children {
		if !c.IsText() && c.Type != "data" && c.Type != "spacer" {
			out = append(out, i)
		}
	}
	return out
}

func content(root *tml.Node, ptr string) string {
	n := root.At(ptr)
	for n != nil && (n.Type == "card" || n.Type == "row") {
		kids := seen(n)
		if i := takesTyping(n); n.Type == "card" && i >= 0 {
			return childPtr(ptr, i)
		}
		if len(kids) == 0 || n.Type == "card" && len(kids) > 1 {
			break
		}
		next := childPtr(ptr, kids[0])
		if t := n.Children[kids[0]].Type; isLayout(t) && t != "row" || t == "card" {
			break
		}
		ptr, n = next, n.Children[kids[0]]
	}
	return ptr
}

func newScene(root *tml.Node, s *loom.Surface, w, h int) *scene {
	sc := &scene{size: image.Rect(0, 0, w, h), rects: map[string]loom.Rect{}}
	for _, p := range s.Parts() {
		sc.rects[p.Pointer] = sc.rects[p.Pointer].Union(p.Rect)
	}
	page := ""
	if kids := seen(root); len(kids) == 1 && root.Children[kids[0]].Type == "col" {
		page = childPtr("", kids[0])
	}
	sc.rects[page] = sc.size
	sc.made, _ = samplesIn(root, root)
	var walk func(n *tml.Node, ptr, card string, closed bool)
	walk = func(n *tml.Node, ptr, card string, closed bool) {
		r := sc.rects[ptr]
		tile := false
		if !isLayout(n.Type) && n.Type != "spacer" {
			in := content(root, ptr)
			tile = in != ptr
			framed := n.Type == "card" || n.Type == "modal"
			made, all := samplesIn(root, n)
			sc.units = append(sc.units, unit{ptr: ptr, in: in, kind: root.At(in).Type, r: r, framed: framed, made: made, all: all})
		}
		if n.Type == "list" || tml.ContentOf(n.Type) != tml.ContentBlocks && n.Type != "tabs" {
			return
		}
		f := flow{ptr: ptr, kind: n.Type, r: r, n: len(n.Children), page: ptr == page, card: card}
		if !r.Empty() {
			f.r = padded(r, n.AttrString("pad"))
		}
		if n.Type == "card" {
			f.card, card = ptr, ptr
		}
		if n.Type == "card" && !r.Empty() {
			f.r = image.Rect(r.Min.X+3, r.Min.Y+1, r.Max.X-3, r.Max.Y-1)
		}
		for i, c := range n.Children {
			p := childPtr(ptr, i)
			if c.IsText() || c.Type == "data" {
				continue
			}
			if cr, ok := sc.rects[p]; ok && !cr.Empty() {
				f.kids = append(f.kids, kid{i, p, cr, !isLayout(c.Type)})
			}
			if ok := !sc.rects[p].Empty(); ok {
				walk(c, p, card, closed || tile)
			}
		}
		switch n.Type {
		case "stack", "split", "tabs", "field":
			return
		}
		if !tile && !closed && !(ptr == "" && page != "") {
			sc.flows = append(sc.flows, f)
		}
	}
	walk(root, "", "", false)
	return sc
}

func padded(r loom.Rect, pad string) loom.Rect {
	var n []int
	for s := range strings.FieldsSeq(pad) {
		v, _ := strconv.Atoi(s)
		n = append(n, max(v, 0))
	}
	switch len(n) {
	case 1:
		n = []int{n[0], n[0], n[0], n[0]}
	case 2:
		n = []int{n[0], n[1], n[0], n[1]}
	case 4:
	default:
		return r
	}
	in := image.Rectangle{Min: image.Pt(r.Min.X+n[3], r.Min.Y+n[0]), Max: image.Pt(r.Max.X-n[1], r.Max.Y-n[2])}
	if in.Dx() < 1 || in.Dy() < 1 {
		return r
	}
	return in
}

func (sc *scene) unitsAt(x, y int) []unit {
	var out []unit
	for _, u := range sc.units {
		if (image.Point{X: x, Y: y}).In(u.r) {
			out = append(out, u)
		}
	}
	return out
}

func (sc *scene) unit(ptr string) (unit, bool) {
	for _, u := range sc.units {
		if u.ptr == ptr {
			return u, true
		}
	}
	return unit{}, false
}

func (sc *scene) outer(ptr string) string {
	best := ""
	for _, u := range sc.units {
		if u.ptr != ptr && inside(ptr, u.ptr) && len(u.ptr) > len(best) {
			best = u.ptr
		}
	}
	return best
}

func (sc *scene) flow(ptr string) *flow {
	for i := range sc.flows {
		if sc.flows[i].ptr == ptr {
			return &sc.flows[i]
		}
	}
	return nil
}

func (f *flow) across() bool { return f.kind == "row" || f.kind == "grid" }

func (sc *scene) slot(f *flow, index int) slot {
	s := slot{parent: f.ptr, index: index}
	at := len(f.kids)
	for k, c := range f.kids {
		if c.i >= index {
			at = k
			break
		}
	}
	if f.across() {
		row := f.r
		switch {
		case len(f.kids) == 0:
			s.line = image.Rect(f.r.Min.X, f.r.Min.Y, f.r.Min.X+1, f.r.Max.Y)
			return s
		case at < len(f.kids):
			k := f.kids[at].r
			row = k
			s.line = image.Rect(k.Min.X-1, k.Min.Y, k.Min.X, k.Max.Y)
			if at > 0 && f.kids[at-1].r.Min.Y == k.Min.Y {
				s.line = s.line.Add(image.Pt(-max(k.Min.X-f.kids[at-1].r.Max.X-1, 0)/2, 0))
			}
		default:
			row = f.kids[at-1].r
			s.line = image.Rect(row.Max.X, row.Min.Y, row.Max.X+1, row.Max.Y)
		}
		if f.kind == "row" {
			s.line.Min.Y, s.line.Max.Y = f.r.Min.Y, f.r.Max.Y
		} else if n := len(f.kids); n < 6 && n > 0 && f.kids[0].r.Min.Y == f.kids[n-1].r.Min.Y {
			s.cols = n + 1
		}
		return s
	}
	if len(f.kids) == 0 {
		s.line, s.box = f.r, f.r.Dy() >= 3 && f.r.Dx() >= 12
		if s.box {
			s.line.Max.Y = min(s.line.Max.Y, s.line.Min.Y+7)
			return s
		}
		s.line.Max.Y = s.line.Min.Y + 1
		return s
	}
	if at == len(f.kids) {
		y := f.kids[at-1].r.Max.Y
		free := f.r.Max.Y - y
		if f.page && free >= 5 {
			s.line, s.box = image.Rect(f.r.Min.X, y+1, f.r.Max.X, y+1+min(free-1, 5)), true
			return s
		}
		s.line = image.Rect(f.r.Min.X, y, f.r.Max.X, y+1)
		if y >= sc.size.Max.Y {
			s.line = s.line.Add(image.Pt(0, sc.size.Max.Y-y))
		}
		return s
	}
	y := f.kids[at].r.Min.Y - 1
	s.line = image.Rect(f.r.Min.X, y, f.r.Max.X, y+1)
	return s
}

func (sc *scene) end() (slot, bool) {
	for i := range sc.flows {
		if f := &sc.flows[i]; f.page {
			return sc.slot(f, f.n), true
		}
	}
	return slot{}, false
}

func (sc *scene) takes(f *flow, moving string, card bool) bool {
	if moving != "" && inside(f.ptr, moving) {
		return false
	}
	if !card || f.card == "" || len(f.kids) == 0 {
		return true
	}
	for _, k := range f.kids {
		if k.unit && slices.ContainsFunc(sc.units, func(u unit) bool { return u.ptr == k.ptr && u.framed }) {
			return true
		}
	}
	return false
}

func dist(p image.Point, r loom.Rect) int {
	dx := max(r.Min.X-p.X, 0, p.X-r.Max.X+1)
	dy := max(r.Min.Y-p.Y, 0, p.Y-r.Max.Y+1)
	return dx + dy*2
}

func (sc *scene) slotAt(x, y int, moving string, card bool) (slot, bool) {
	pt := image.Pt(x, y)
	if !pt.In(sc.size.Inset(-2)) {
		return slot{}, false
	}
	var f *flow
	for i := range sc.flows {
		c := &sc.flows[i]
		if !sc.takes(c, moving, card) {
			continue
		}
		if (c.page || pt.In(c.r)) && (f == nil || len(c.ptr) >= len(f.ptr)) {
			f = c
		}
	}
	if f == nil {
		return slot{}, false
	}
	if f.across() && len(f.kids) > 0 {
		near := f.kids[0]
		for _, k := range f.kids {
			if dist(pt, k.r) < dist(pt, near.r) {
				near = k
			}
		}
		parent, index := parentOf(f.ptr)
		up := sc.flow(parent)
		if edge := max(near.r.Dy()/4, 1); up != nil && near.r.Dy() >= 4 {
			if pt.Y < near.r.Min.Y+edge {
				return sc.slot(up, index), true
			}
			if pt.Y >= near.r.Max.Y-edge {
				return sc.slot(up, index+1), true
			}
		}
		i := near.i
		if pt.X >= (near.r.Min.X+near.r.Max.X)/2 {
			i++
		}
		return sc.slot(f, i), true
	}
	end := 0
	for _, k := range f.kids {
		if y >= k.r.Max.Y {
			end = k.i + 1
			continue
		}
		if y < k.r.Min.Y || !k.unit {
			break
		}
		if side := min(max(k.r.Dx()/5, 3), 14); k.r.Dx() >= 12 && k.ptr != moving {
			if x < k.r.Min.X+side {
				return slot{parent: k.ptr, index: 0, wrap: "row", line: image.Rect(k.r.Min.X-1, k.r.Min.Y, k.r.Min.X, k.r.Max.Y)}, true
			}
			if x >= k.r.Max.X-side {
				return slot{parent: k.ptr, index: 1, wrap: "row", line: image.Rect(k.r.Max.X, k.r.Min.Y, k.r.Max.X+1, k.r.Max.Y)}, true
			}
		}
		end = k.i
		if y >= (k.r.Min.Y+k.r.Max.Y)/2 {
			end = k.i + 1
		}
		break
	}
	if len(f.kids) > 0 && end > f.kids[len(f.kids)-1].i {
		end = f.n
	}
	return sc.slot(f, end), true
}

func (sc *scene) slots(moving string, card bool) []slot {
	var out []slot
	var add func(f *flow)
	add = func(f *flow) {
		if !sc.takes(f, moving, card) {
			return
		}
		for _, k := range f.kids {
			if k.ptr != moving {
				out = append(out, sc.slot(f, k.i))
			}
			for i := range sc.flows {
				if c := &sc.flows[i]; inside(c.ptr, k.ptr) && sc.owner(c.ptr) == f.ptr {
					add(c)
				}
			}
		}
		out = append(out, sc.slot(f, f.n))
	}
	for i := range sc.flows {
		if sc.owner(sc.flows[i].ptr) == "-" {
			add(&sc.flows[i])
		}
	}
	return out
}

func (sc *scene) owner(ptr string) string {
	best := "-"
	for _, f := range sc.flows {
		if f.ptr != ptr && inside(ptr, f.ptr) && (best == "-" || len(f.ptr) > len(best)) {
			best = f.ptr
		}
	}
	return best
}

func (sc *scene) next(from string, dx, dy int) (string, bool) {
	group := "-"
	if from != "" {
		group = sc.outer(from)
	}
	var cur loom.Rect
	if u, ok := sc.unit(from); ok {
		cur = u.r
	} else {
		for _, u := range sc.units {
			return u.ptr, true
		}
		return "", false
	}
	best, score := "", 1<<30
	for _, u := range sc.units {
		if u.ptr == from || sc.outer(u.ptr) != group || u.r.Empty() {
			continue
		}
		ahead, aside := 0, 0
		if dx != 0 {
			ahead = (u.r.Min.X - cur.Min.X) * dx
			aside = max(u.r.Min.Y-cur.Max.Y+1, cur.Min.Y-u.r.Max.Y+1, 0) * 8
			if aside > 0 {
				continue
			}
		} else {
			ahead = (u.r.Min.Y - cur.Min.Y) * dy * 4
			aside = max(u.r.Min.X-cur.Min.X, cur.Min.X-u.r.Min.X)
		}
		if ahead <= 0 {
			continue
		}
		if s := ahead*2 + aside; s < score {
			best, score = u.ptr, s
		}
	}
	return best, best != ""
}
