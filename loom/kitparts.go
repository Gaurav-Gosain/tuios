package loom

import (
	"strconv"
	"time"

	"tuios.dev/cell"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
)

type alertWidget struct{ a kit.Alert }

func (w *alertWidget) measure(_ *Surface, _ *box, maxW int) (int, int) {
	return maxW, w.a.Height(maxW)
}

func (w *alertWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	g, _ := s.kitGround(b)
	if f, prev, ok := c.kit(r, g, 0); ok {
		w.a.Draw(f, kitRect(r))
		f.Restore(prev)
	}
}

func kitRect(r Rect) cell.Rect { return cell.Rect{X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()} }

type navWidget struct {
	kind  string
	items []string
	at, n int
	bind  string
	pick  func(ui.Event) ui.Action
}

func (s *Surface) buildNav(b *box, vars map[string]any) widget {
	n := b.src
	w := &navWidget{kind: n.Type, bind: b.scope.place(n.AttrString("bind"))}
	for _, it := range s.data(n, "items", vars) {
		w.items = append(w.items, tml.Stringify(it))
	}
	switch n.Type {
	case "breadcrumb":
		w.n = len(w.items)
		w.at = w.n - 1
		if c, ok := s.view.Cursor[b.key]; ok {
			w.at, _ = strconv.Atoi(c)
		}
	case "pagination":
		w.n = s.count(n, "pages", vars, 1, 1, 1e6)
		v := s.fieldValue(n, b.base, w.bind, vars)
		w.at = int(numberOf(v, 1)) - 1
	case "steps":
		w.n = len(w.items)
		w.at = s.count(n, "value", vars, 1, 1, 1000) - 1
	}
	w.at = clampInt(w.at, 0, max(w.n-1, 0))
	return w
}

func (w *navWidget) measure(_ *Surface, _ *box, maxW int) (int, int) {
	if w.kind == "steps" {
		return maxW, 2
	}
	return maxW, 1
}

func (w *navWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	g, _ := s.kitGround(b)
	f, prev, ok := c.kit(r, g, 0)
	if !ok {
		return
	}
	defer f.Restore(prev)
	focused := s.focused() == b
	switch w.kind {
	case "breadcrumb":
		bc := kit.Breadcrumb{Items: w.items, At: w.at, Focused: focused}
		bc.Draw(f, kitRect(r))
		w.pick = bc.Update
	case "pagination":
		p := kit.Pagination{Page: w.at, Pages: w.n, Focused: focused}
		p.Draw(f, kitRect(r))
		w.pick = p.Update
	case "steps":
		st := kit.Steps{Items: w.items, At: w.at}
		st.Draw(f, kitRect(r))
	}
}

func (s *Surface) clickNav(b *box, w *navWidget, x, y int) (Result, error) {
	if w.pick != nil {
		a := w.pick(ui.Click(x, y))
		switch a.Kind {
		case ui.Change:
			return s.put(b, w.bind, b.base, float64(a.Index+1), true)
		case ui.Activate:
			w.at = a.Index
			s.view.Cursor[b.key] = strconv.Itoa(a.Index)
			s.markView(b.key)
			res, _, err := s.pickKey(b, "enter")
			res.View = true
			return res, err
		}
	}
	return Result{View: true}, nil
}

type accordionWidget struct {
	a kit.Accordion
}

func (s *Surface) buildAccordion(b *box, vars map[string]any) widget {
	n := b.src
	w := &accordionWidget{a: kit.Accordion{Multiple: s.flag(n, "multi", vars, false)}}
	for _, it := range s.data(n, "items", vars) {
		m, _ := it.(map[string]any)
		w.a.Items = append(w.a.Items, kit.AccordionItem{Title: tml.Stringify(m["title"]), Body: tml.Stringify(m["body"])})
	}
	first := s.count(n, "open", vars, 0, 0, 1000) - 1
	for i := range w.a.Items {
		open, ok := s.view.Fold[b.key+"#"+strconv.Itoa(i)]
		if !ok {
			open = i == first
		}
		if open {
			w.a.Toggle(i, s.now)
		}
	}
	if c, ok := s.view.Cursor[b.key]; ok {
		w.a.Cursor, _ = strconv.Atoi(c)
	}
	return w
}

func (w *accordionWidget) titleAt(y, width int, now time.Time) int {
	top := 0
	for i := range w.a.Items {
		part := kit.Accordion{Items: w.a.Items[i : i+1]}
		if w.a.IsOpen(i) {
			part.Toggle(0, now)
		}
		if y == top {
			return i
		}
		top += part.Height(width, now)
	}
	return -1
}

func (w *accordionWidget) measure(s *Surface, _ *box, maxW int) (int, int) {
	return maxW, w.a.Height(maxW, s.now)
}

func (w *accordionWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	g, _ := s.kitGround(b)
	if f, prev, ok := c.kit(r, g, 0); ok {
		w.a.Focused = s.focused() == b
		w.a.Draw(f, kitRect(r))
		f.Restore(prev)
	}
}

type fieldBox struct {
	f kit.Field
}

func (s *Surface) buildFieldBox(b *box, vars map[string]any) widget {
	n := b.src
	b.kids = s.buildChildren(n, b.ptr, b.scope, b)
	return &fieldBox{f: kit.Field{Label: s.str(n, "label", vars), Required: s.flag(n, "required", vars, false),
		Help: s.str(n, "help", vars), Error: s.str(n, "error", vars)}}
}

func (w *fieldBox) rows(b *box, ch int) (h, top int) {
	if len(b.kids) > 0 {
		if fw, ok := b.kids[0].w.(*fieldWidget); ok && fw.well() {
			return max(ch-2, 1), 1
		}
	}
	return ch, 2
}

func (w *fieldBox) measure(s *Surface, b *box, maxW int) (int, int) {
	cw, ch := s.measureCol(b.kids, maxW, 0)
	h, _ := w.rows(b, ch)
	n := w.f.Height(maxW, h)
	if w.f.Help != "" || w.f.Error != "" {
		n++
	}
	return max(cw, width(w.f.Label)+2), n
}

func (w *fieldBox) place(s *Surface, b *box, in Rect) {
	_, ch := s.measureCol(b.kids, in.Dx(), 0)
	_, top := w.rows(b, ch)
	s.placeCol(b, rect(in.Min.X, in.Min.Y+top, in.Dx(), ch))
}

func (w *fieldBox) paint(s *Surface, b *box, c *canvas, r Rect) {
	_, ch := s.measureCol(b.kids, r.Dx(), 0)
	h, _ := w.rows(b, ch)
	g, _ := s.kitGround(b)
	if f, prev, ok := c.kit(r, g, 0); ok {
		w.f.Draw(f, kitRect(r), h)
		f.Restore(prev)
	}
}
