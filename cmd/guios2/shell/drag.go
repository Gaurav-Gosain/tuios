package shell

import (
	"maps"
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	cells "github.com/Gaurav-Gosain/tuios/internal/layout"
)

type columnDrag struct {
	panes *ui.Signal[[]string]
	x, y  *ui.Animated
	mark  *ui.Signal[layout.Rect]

	id     string
	from   ui.Point
	at     ui.Point
	grab   ui.Point
	scroll float32
	on     bool
	target string
	side   string
	loop   *ui.FrameLoop

	shift  *ui.Signal[map[string]float32]
	placed *ui.Signal[bool]
	put    map[string]float32
	was    float32
}

func newColumnDrag() columnDrag {
	return columnDrag{panes: ui.NewSignalFunc([]string(nil), slices.Equal), x: ui.NewAnimated(0, stripGlide), y: ui.NewAnimated(0, stripGlide),
		mark: ui.NewSignal(layout.Rect{}), shift: ui.NewSignalFunc(map[string]float32(nil), maps.Equal), placed: ui.NewSignal(false)}
}

func (t *strip) dragging() bool { return len(t.drag.panes.Get()) > 0 }

func (t *strip) title(id string, e ui.PointerEvent) {
	d := &t.drag
	if e.Button != 0 && e.Kind != ui.PointerCancel {
		return
	}
	switch e.Kind {
	case ui.PointerPress:
		box, ok := t.res.Peek().Rects[id]
		if !ok || len(t.sess.Panes.Peek()) < 2 || t.sess.Zoomed.Peek() != "" {
			d.id = ""
			return
		}
		d.id, d.from, d.at, d.on = id, e.Window, e.Window, false
		d.grab = ui.Point{X: box.X + e.X, Y: box.Y + e.Y}
		d.scroll = t.pos.Peek()
	case ui.PointerMove:
		if d.id != id {
			return
		}
		d.at = e.Window
		if !d.on {
			if abs32(d.at.X-d.from.X) < dragSlop && abs32(d.at.Y-d.from.Y) < dragSlop {
				return
			}
			if !t.pickUp(id) {
				d.id = ""
				return
			}
		}
		t.carry()
	case ui.PointerRelease:
		if d.id == id && d.on {
			t.drop()
		}
		t.letGo()
	case ui.PointerCancel:
		t.letGo()
	}
}

func (t *strip) pickUp(id string) bool {
	r, d := t.res.Peek(), &t.drag
	if t.floats(id) {
		d.on = t.take(id, false)
		return d.on
	}
	i := slices.Index(r.Order, id)
	if i < 0 || i >= len(r.Order)-r.Floats {
		return false
	}
	panes := []string{id}
	if r.Strip != nil {
		for _, c := range r.Columns() {
			if slices.Contains(c.Panes, id) {
				panes = c.Panes
			}
		}
	}
	d.on = true
	d.placed.Set(false)
	d.was = r.Rects[panes[0]].X
	d.panes.Set(panes)
	if r.Strip != nil && d.loop != nil {
		d.loop.Start()
	}
	return true
}

func (t *strip) carry() {
	r, d := t.res.Peek(), &t.drag
	if t.float.id.Peek() != "" {
		t.moveFloat()
		return
	}
	moved := float32(0)
	if r.Strip != nil {
		moved = t.pos.Peek() - d.scroll
	}
	d.x.Jump(d.at.X - d.from.X + moved)
	y := d.at.Y - d.from.Y
	if r.Strip != nil {
		y = clamp32(y/4, -12, 12)
	}
	d.y.Jump(y)
	p := ui.Point{X: d.grab.X + d.at.X - d.from.X + moved, Y: d.grab.Y + d.at.Y - d.from.Y}
	d.target, d.side = "", ""
	mark := layout.Rect{}
	if r.Strip != nil {
		mark = t.landing(r, d.at.X-d.from.X+moved)
	} else {
		for _, id := range r.Order[:len(r.Order)-r.Floats] {
			b := r.Rects[id]
			if id != d.id && p.X >= b.X && p.X < b.X+b.W && p.Y >= b.Y && p.Y < b.Y+b.H {
				d.target, mark = id, b
				d.side, mark = t.beside(id, p, b)
			}
		}
	}
	d.mark.Set(mark)
}

func (t *strip) beside(target string, p ui.Point, box layout.Rect) (string, layout.Rect) {
	tree := t.sess.Layout.Peek()
	g, ok := t.grid()
	if tree == nil || !ok || t.sess.LayoutMode.Peek() == "master-stack" {
		return "", box
	}
	x, y := g.cell(p)
	left, top := g.cell(ui.Point{X: box.X, Y: box.Y})
	right, bottom := g.cell(ui.Point{X: box.X + box.W, Y: box.Y + box.H})
	side := ""
	switch cells.DropEdge(cells.Rect{X: left, Y: top, W: right - left + 1, H: bottom - top + 1}, x, y, 0, 0.5) {
	case cells.PreselectionLeft:
		side = "left"
	case cells.PreselectionRight:
		side = "right"
	case cells.PreselectionUp:
		side = "up"
	case cells.PreselectionDown:
		side = "down"
	default:
		return "", box
	}
	size := t.size()
	r := layout.Compute(layout.Input{Tree: tree.Move(t.drag.id, target, side), Panes: t.sess.Panes.Peek(), W: size.Width, H: size.Height, Gap: theme.PaneGap})
	return side, r.Rects[t.drag.id]
}

func (t *strip) landing(r layout.Result, x float32) layout.Rect {
	d, cols := &t.drag, r.Columns()
	own := slices.IndexFunc(cols, func(c layout.Column) bool { return slices.Contains(c.Panes, d.id) })
	if own < 0 {
		return layout.Rect{}
	}
	c := cols[own]
	to := own
	for i, o := range cols {
		mid := o.X + o.W/2
		if i > own && c.X+c.W+x > mid || i < own && c.X+x < mid && i < to {
			to = i
		}
	}
	at, step := c.X, c.W+theme.PaneGap
	shift := map[string]float32{}
	for i, o := range cols {
		by := float32(0)
		switch {
		case i > own && i <= to:
			by = -step
		case i < own && i >= to:
			by = step
		default:
			continue
		}
		for _, id := range o.Panes {
			shift[id] = by
		}
	}
	switch {
	case to > own:
		d.target, d.side = cols[to].Panes[0], "right"
		at = cols[to].X + cols[to].W - c.W
	case to < own:
		d.target, d.side = cols[to].Panes[0], "left"
		at = cols[to].X
	}
	d.shift.Set(shift)
	d.put = map[string]float32{}
	for _, id := range c.Panes {
		d.put[id] = at - c.X
	}
	first, last := r.Rects[c.Panes[0]], r.Rects[c.Panes[len(c.Panes)-1]]
	return layout.Rect{X: at, Y: first.Y, W: c.W, H: last.Y + last.H - first.Y}
}

func (t *strip) edgeScroll(f ui.Frame) bool {
	x, ok := t.now()
	d := &t.drag
	if !ok || !d.on {
		return false
	}
	at := d.grab.X - d.scroll + d.at.X - d.from.X
	speed := float32(0)
	if at < stripEdge {
		speed = at - stripEdge
	} else if right := x.View - stripEdge; at > right {
		speed = at - right
	}
	if speed == 0 {
		return true
	}
	speed = clamp32(speed/stripEdge, -1, 1) * 900
	to := clamp32(t.pos.Peek()+speed*float32(f.Delta.Seconds()), 0, x.End())
	if to == t.pos.Peek() {
		return true
	}
	t.held, t.goal = true, to
	t.pos.Jump(to)
	t.push()
	t.settleIn(stripIdle)
	t.carry()
	return true
}

func (t *strip) drop() {
	d := &t.drag
	if t.float.id.Peek() != "" {
		t.dropFloat()
		return
	}
	if d.target == "" {
		return
	}
	if d.side != "" && t.res.Peek().Strip == nil {
		t.st.Arrange(proto.ArrangeParams{Session: t.sess.ID, Op: "move", Pane: d.id, Target: d.target, Mode: d.side})
		return
	}
	if d.side == "" {
		t.st.SwapPanes(t.sess.ID, d.id, d.target)
		return
	}
	d.placed.Set(true)
	t.c.After(stripPatient, t.place)
	t.st.Arrange(proto.ArrangeParams{Session: t.sess.ID, Op: "scroll.put", Pane: d.id, Target: d.target, Mode: d.side})
}

func (t *strip) letGo() {
	d := &t.drag
	if d.loop != nil {
		d.loop.Stop()
	}
	d.mark.Set(layout.Rect{})
	if t.float.id.Peek() != "" {
		t.release()
		d.id, d.on = "", false
		return
	}
	if d.on && !d.placed.Peek() {
		d.shift.Set(nil)
		t.fly()
	}
	d.id, d.on = "", false
}

func (t *strip) fly() {
	d := &t.drag
	d.x.Animate(0, stripGlide)
	d.y.Animate(0, stripGlide)
	t.c.After(2*stripIdle, func() {
		if !d.on && !d.placed.Peek() {
			d.panes.Set(nil)
		}
	})
}

func (t *strip) place() {
	d := &t.drag
	if !d.placed.Peek() {
		return
	}
	if by, ok := d.put[firstOf(d.panes.Peek())]; ok && t.moved(d.panes.Peek()) {
		d.x.Jump(d.x.Peek() - by)
	}
	d.shift.Set(nil)
	t.fly()
	t.c.After(stripIdle/2, func() { d.placed.Set(false) })
}

func (t *strip) moved(panes []string) bool {
	r := t.res.Peek()
	return len(panes) > 0 && r.Strip != nil && r.Rects[panes[0]].X != t.drag.was
}

func firstOf(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

func (t *strip) watchDrag() {
	d := &t.drag
	d.loop = ui.OnFrame(t.edgeScroll)
	d.loop.Stop()
	ui.Watch(func() float32 { return t.res.Get().Rects[firstOf(d.panes.Get())].X }, func(float32, float32) {
		if d.placed.Peek() && t.moved(d.panes.Peek()) {
			t.place()
		}
	})
}

func (t *strip) marker() {
	box := ui.NewMemo(t.drag.mark.Get)
	column := func() bool { return t.res.Get().Strip != nil }
	ui.Box().Style(s.Position(s.Absolute), s.BorderWidth(1.5), s.BorderColor(theme.FocusLine), s.Background(theme.AccentSoft), s.Radius(theme.PaneRadius),
		s.ZIndex(func() int {
			if column() {
				return 0
			}
			return markerLayer
		}),
		s.Left(func() float32 { return box.Get().X }), s.Top(func() float32 { return box.Get().Y }),
		s.Width(func() float32 { return box.Get().W }), s.Height(func() float32 { return box.Get().H }),
		ui.LivePose(func() s.Transform {
			if !column() {
				return s.Transform{}
			}
			return s.Transform{X: -t.pos.Get()}
		}),
	).PassThrough(true)
}
