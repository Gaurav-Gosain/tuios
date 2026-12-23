package editor

import (
	"bytes"
	"slices"
	"strconv"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
)

type canvasSize struct {
	name string
	w, h int
}

var canvasSizes = []canvasSize{{"This window", 0, 0}, {"Small window", 80, 24}, {"Big window", 120, 30}, {"Phone", 44, 32}}

func (e *Editor) canvasRect() cell.Rect {
	r := e.geo.pane
	in := cell.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
	s := canvasSizes[e.size]
	if s.w == 0 {
		return in
	}
	w, h := min(s.w, in.W), min(s.h, in.H)
	return cell.Rect{X: in.X + (in.W-w)/2, Y: in.Y + (in.H-h)/2, W: w, H: h}
}

func (e *Editor) drawSize() {
	p, r, h := &e.p, e.geo.pane, e.p.h
	c := e.canvas
	if c.W < r.W-2 || c.H < r.H-2 {
		p.box(cell.Rect{X: c.X - 1, Y: c.Y - 1, W: c.W + 2, H: c.H + 2}.Intersect(r), h.line, "", h.dim, dashLine)
		p.box(r, h.line, "Your app", h.ink, solidLine)
	}
	if e.mode != trying && e.size == 0 {
		return
	}
	label := " " + canvasSizes[e.size].name + "  " + strconv.Itoa(c.W) + " x " + strconv.Itoa(c.H) + " ▾ "
	x, y := r.X+r.W-2-len(label)+2, r.Y+r.H-1
	if x < r.X+4 {
		return
	}
	p.text(x, y, label, h.dim, false)
	e.hit(cell.Rect{X: x, Y: y, W: len(label) - 2, H: 1}, "size", -1, func() { e.openSizes(x, y-len(canvasSizes)-2) })
}

func (e *Editor) openSizes(x, y int) {
	m := &menu{x: x, y: y, at: e.size}
	for i, s := range canvasSizes {
		name := s.name
		if s.w > 0 {
			name += "  " + strconv.Itoa(s.w) + " x " + strconv.Itoa(s.h)
		}
		m.items = append(m.items, menuItem{name: name, do: func() { e.size, e.stale = i, true }})
	}
	e.menu = m
}

func (e *Editor) sizeTo() (int, int) {
	u, _ := e.sc.unit(e.sizing.ptr)
	at := e.onScreen(u.r)
	w, h := at.W, at.H
	if e.canWiden(e.sizing.ptr) {
		w = max(e.sizing.x-at.X+1, 6)
	}
	if tallNode(e.doc.Root(), e.sizing.ptr) != "" {
		h = max(e.sizing.y-at.Y+1, 3)
	}
	return w, h
}

func (e *Editor) drawSizing() {
	u, ok := e.sc.unit(e.sizing.ptr)
	if !ok {
		return
	}
	p, h := &e.p, e.p.h
	at := e.onScreen(u.r)
	w, tall := e.sizeTo()
	r := cell.Rect{X: at.X, Y: at.Y, W: w, H: tall}.Intersect(e.geo.pane)
	p.box(r, h.blue, "", h.blue, dashLine)
	p.set(r.X+r.W-1, r.Y+r.H-1, p.dot(), h.blue)
	p.text(r.X+2, r.Y, " "+strconv.Itoa(w)+" x "+strconv.Itoa(tall)+" ", h.blue, true)
}

const bigRows = 3

func tallNode(root *tml.Node, ptr string) string {
	in := content(root, ptr)
	switch root.At(in).Type {
	case "bar", "line", "area", "pie", "table", "heatmap", "histogram", "sparkline", "image", "list", "textarea", "code", "markdown":
		return in
	}
	return ""
}

func (e *Editor) canWiden(ptr string) bool {
	up, _ := parentOf(ptr)
	n := e.doc.Root().At(up)
	return n != nil && isBox(e.doc.Root().At(ptr).Type) && (n.Type != "grid" || e.oneLine(up))
}

func (e *Editor) resize(ptr string, w, h int) error {
	u, ok := e.sc.unit(ptr)
	if !ok {
		return nil
	}
	return e.doc.Group(func() error {
		if in := tallNode(e.doc.Root(), ptr); in != "" && h != u.r.Dy() {
			r := e.sc.rects[in]
			if err := e.doc.Set(in, "h", strconv.Itoa(max(r.Dy()+h-u.r.Dy(), 1))); err != nil {
				return err
			}
		}
		if w == u.r.Dx() || !e.canWiden(ptr) {
			return nil
		}
		return e.widen(ptr, u.r.Dx(), max(w, 6))
	})
}

func (e *Editor) widen(ptr string, was, w int) error {
	up, _ := parentOf(ptr)
	f := e.sc.flow(up)
	if f == nil {
		return nil
	}
	if f.kind == "grid" {
		if err := asRow(e.doc, up); err != nil {
			return err
		}
	} else if f.kind != "row" {
		if w >= f.r.Dx() {
			return e.doc.Unset(ptr, "w")
		}
		return e.doc.Set(ptr, "w", strconv.Itoa(w))
	}
	total, others := 0, 0
	for _, k := range f.kids {
		if isBox(e.doc.Root().At(k.ptr).Type) {
			total += k.r.Dx()
			if k.ptr != ptr {
				others++
			}
		}
	}
	if others == 0 {
		return e.doc.Set(ptr, "w", strconv.Itoa(min(w, f.r.Dx())))
	}
	w = min(w, total-6*others)
	rest := total - was
	g := 0
	shares := map[string]int{}
	for _, k := range f.kids {
		if !isBox(e.doc.Root().At(k.ptr).Type) {
			continue
		}
		s := w
		if k.ptr != ptr {
			s = max(k.r.Dx()*(total-w)/max(rest, 1), 1)
		}
		shares[k.ptr], g = s, gcd(g, s)
	}
	for _, k := range f.kids {
		if s, ok := shares[k.ptr]; ok {
			if err := e.doc.Set(k.ptr, "w", "fill:"+strconv.Itoa(s/g)); err != nil {
				return err
			}
		}
	}
	return nil
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return max(a, 1)
}

func (e *Editor) oneLine(ptr string) bool {
	f := e.sc.flow(ptr)
	if f == nil || len(f.kids) < 2 {
		return false
	}
	return !slices.ContainsFunc(f.kids, func(k kid) bool {
		return k.r.Min.Y != f.kids[0].r.Min.Y || !isBox(e.doc.Root().At(k.ptr).Type)
	})
}

func asRow(d *edit.Doc, ptr string) error {
	inner, err := d.Inner(ptr)
	if err != nil {
		return err
	}
	n, src := d.Root().At(ptr), d.Source()
	from := bytes.LastIndexByte(src[:n.Pos.Offset], '\n') + 1
	if in := string(src[from:n.Pos.Offset]); blank(in) {
		inner = strings.ReplaceAll(inner, "\n"+in, "\n")
	}
	head := "<row"
	if v := n.AttrString("gap"); v != "" {
		head += " " + edit.Attr("gap", v)
	}
	return d.Replace(ptr, head+rest(n)+">"+inner+"</row>")
}

func (e *Editor) canSize(ptr string) bool {
	return e.canWiden(ptr) || tallNode(e.doc.Root(), ptr) != ""
}

func (e *Editor) openSize(ptr string, x, y int) {
	m := &menu{x: x, y: y, at: -1}
	add := func(name string, dw, dh int) {
		i := len(m.items)
		m.items = append(m.items, menuItem{name: name, do: func() {
			if u, ok := e.sc.unit(ptr); ok {
				e.changed(e.resize(ptr, u.r.Dx()+dw, u.r.Dy()+dh))
				m.at, e.menu = i, m
			}
		}})
	}
	if e.canWiden(ptr) {
		add("Wider", 4, 0)
		add("Narrower", -4, 0)
	}
	if tallNode(e.doc.Root(), ptr) != "" {
		add("Taller", 0, 2)
		add("Shorter", 0, -2)
	}
	e.menu = m
}
