package shell

import (
	"math"
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	cells "github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	tiledBars   = 400
	floatLayer  = 500
	gripOut     = 8
	gripIn      = 4
	gripCorner  = 20
	snapReach   = 28
	snapCorner  = 0.18
	reachCells  = 20
	reachRows   = 3
	dragLayer   = 950
	markerLayer = 940
)

type floatHold struct {
	id  *ui.Signal[string]
	box *ui.Signal[layout.Rect]

	start layout.Rect
	cells session.ArrangeRect
	at    session.ArrangeRect
	shift [2]int
	size  bool
}

func newFloatHold() floatHold {
	return floatHold{id: ui.NewSignal(""), box: ui.NewSignal(layout.Rect{})}
}

type cellGrid struct {
	box    session.ArrangeRect
	area   layout.Rect
	cw, ch float32
}

func (t *strip) grid() (cellGrid, bool) {
	g := cellGrid{}
	if a := t.sess.Arrange.Peek(); a != nil {
		g.box = a.Box
	}
	if g.box.W <= 0 || g.box.H <= 0 {
		cols, rows := t.st.GridOf(t.sess)
		g.box = session.ArrangeRect{W: cols, H: rows}
	}
	size := t.size()
	half := float32(theme.PaneGap) / 2
	g.area = layout.Rect{X: -half, Y: -half, W: size.Width + theme.PaneGap, H: size.Height + theme.PaneGap}
	if g.box.W <= 0 || g.box.H <= 0 || g.area.W <= 0 || g.area.H <= 0 {
		return g, false
	}
	g.cw, g.ch = g.area.W/float32(g.box.W), g.area.H/float32(g.box.H)
	return g, true
}

func (g cellGrid) cell(p ui.Point) (x, y int) {
	return g.box.X + int((p.X-g.area.X)/g.cw), g.box.Y + int((p.Y-g.area.Y)/g.ch)
}

func (g cellGrid) dips(r cells.Rect) layout.Rect {
	half := float32(theme.PaneGap) / 2
	return layout.Rect{
		X: g.area.X + float32(r.X-g.box.X)*g.cw + half, Y: g.area.Y + float32(r.Y-g.box.Y)*g.ch + half,
		W: max(float32(r.W)*g.cw-theme.PaneGap, 0), H: max(float32(r.H)*g.ch-theme.PaneGap, 0),
	}
}

func (g cellGrid) bounds() cells.Rect {
	return cells.Rect{X: g.box.X, Y: g.box.Y, W: g.box.W, H: g.box.H}
}

func (t *strip) floats(id string) bool {
	r := t.res.Peek()
	return slices.Contains(r.Order[len(r.Order)-r.Floats:], id)
}

func (t *strip) lifted(id string) bool { return t.float.id.Get() == id && !t.float.size }

func (t *strip) take(id string, size bool) bool {
	a := t.sess.Arrange.Peek()
	box, ok := t.res.Peek().Rects[id]
	if a == nil || !ok || !t.floats(id) || t.sess.Zoomed.Peek() != "" {
		return false
	}
	f := &t.float
	f.cells, ok = a.Rects[id]
	if !ok {
		return false
	}
	f.start, f.size, f.shift = box, size, [2]int{}
	f.at = session.ArrangeRect{X: a.Box.X + a.Box.W/2, Y: a.Box.Y + a.Box.H/2}
	f.box.Set(box)
	f.id.Set(id)
	return true
}

func (t *strip) moveFloat() {
	d, f := &t.drag, &t.float
	g, ok := t.grid()
	if !ok {
		return
	}
	r := f.start
	wide := min(reachCells*g.cw, r.W, g.area.W)
	r.X = clamp32(r.X+d.at.X-d.from.X, g.area.X-(r.W-wide), g.area.X+g.area.W-wide)
	r.Y = clamp32(r.Y+d.at.Y-d.from.Y, 0, g.area.Y+g.area.H-reachRows*g.ch)
	f.shift = [2]int{int(math.Round(float64((r.X - f.start.X) / g.cw))), int(math.Round(float64((r.Y - f.start.Y) / g.ch)))}
	f.box.Set(r)
	f.at = session.ArrangeRect{X: g.box.X + g.box.W/2, Y: g.box.Y + g.box.H/2}
	mark := layout.Rect{}
	far := max(abs32(d.at.X-d.from.X), abs32(d.at.Y-d.from.Y)) >= snapReach
	if t.sess.LayoutMode.Peek() == "floating" {
		if where, ok := snapAt(g, ui.Point{X: d.grab.X + d.at.X - d.from.X, Y: d.grab.Y + d.at.Y - d.from.Y}); ok && far {
			f.at = where
			mark = g.dips(cells.SnapBounds(g.bounds(), cells.SnapZoneAt(g.bounds(), where.X, where.Y)))
		}
	}
	d.mark.Set(mark)
}

func snapSide(v, from, size, reach float32) int {
	switch {
	case v <= from+reach:
		return -1
	case v >= from+size-reach:
		return 1
	}
	return 0
}

func snapAt(g cellGrid, p ui.Point) (session.ArrangeRect, bool) {
	x, y := snapSide(p.X, g.area.X, g.area.W, snapReach), snapSide(p.Y, g.area.Y, g.area.H, snapReach)
	if x == 0 && y == 0 {
		return session.ArrangeRect{}, false
	}
	if x == 0 {
		x = snapSide(p.X, g.area.X, g.area.W, g.area.W*snapCorner)
	}
	if y == 0 {
		y = snapSide(p.Y, g.area.Y, g.area.H, g.area.H*snapCorner)
	}
	if x == 0 && y > 0 {
		return session.ArrangeRect{}, false
	}
	return session.ArrangeRect{X: g.box.X + g.box.W/2 + x*g.box.W/2, Y: g.box.Y + g.box.H/2 + y*g.box.H/2}, true
}

func (t *strip) dropFloat() {
	f := &t.float
	r := f.cells
	r.X, r.Y = r.X+f.shift[0], r.Y+f.shift[1]
	at := f.at
	t.st.PlacePane(t.sess.ID, f.id.Peek(), r, &at)
}

func (t *strip) release() {
	if t.float.id.Peek() != "" {
		t.float.id.Set("")
	}
}

func (t *strip) grips() {
	floats := ui.NewMemoFunc(func() []string {
		r := t.res.Get()
		if t.sess.Zoomed.Get() != "" {
			return nil
		}
		return slices.Clone(r.Order[len(r.Order)-r.Floats:])
	}, slices.Equal)
	ui.For(floats, func(id string) string { return id }, t.grip)
}

func (t *strip) grip(id string) {
	box := ui.NewMemo(func() layout.Rect { return t.res.Get().Rects[id] })
	z := ui.NewMemo(func() int { return t.layer(id) + 1 })
	ui.Box().Style(s.Position(s.Absolute), s.ZIndex(z.Get),
		s.Left(func() float32 { return box.Get().X - gripOut }), s.Top(func() float32 { return box.Get().Y - gripOut }),
		s.Width(func() float32 { return box.Get().W + 2*gripOut }), s.Height(func() float32 { return box.Get().H + 2*gripOut }),
	).PassThrough(true).Children(func() {
		for _, y := range []int{0, -1, 1} {
			for _, x := range []int{0, -1, 1} {
				if x != 0 || y != 0 {
					t.handle(id, x, y)
				}
			}
		}
	})
}

func (t *strip) handle(id string, x, y int) {
	const thick = gripOut + gripIn
	name, cursor := "Resize the pane", s.CursorResizeNWSE
	at := s.Of(s.Position(s.Absolute), s.Align(s.Center), s.Justify(s.Center))
	switch {
	case y == 0:
		cursor = s.CursorResizeEW
		at = s.Of(at, s.Top(gripCorner), s.Bottom(gripCorner), s.Width(thick))
	case x == 0:
		cursor = s.CursorResizeNS
		at = s.Of(at, s.Left(gripCorner), s.Right(gripCorner), s.Height(thick))
	default:
		if x != y {
			cursor = s.CursorResizeNESW
		}
		at = s.Of(at, s.Width(gripCorner), s.Height(gripCorner))
	}
	if x < 0 {
		at = s.Of(at, s.Left(0))
	} else if x > 0 {
		at = s.Of(at, s.Right(0))
	}
	if y < 0 {
		at = s.Of(at, s.Top(0))
	} else if y > 0 {
		at = s.Of(at, s.Bottom(0))
	}
	hover := ui.NewSignal(false)
	held := false
	var from ui.Point
	var to session.ArrangeRect
	el := ui.Box().Style(at, s.Cursor(cursor)).Label(name).OnHover(hover.Set).OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 && e.Kind != ui.PointerCancel {
			return
		}
		switch e.Kind {
		case ui.PointerPress:
			if t.sess.Focus.Peek() != id {
				t.st.FocusPane(t.sess.ID, id)
			}
			from, held = e.Window, t.take(id, true)
			to = t.float.cells
		case ui.PointerMove:
			if held {
				to = t.stretch(x, y, e.Window.X-from.X, e.Window.Y-from.Y)
			}
		case ui.PointerRelease:
			if held && to != t.float.cells {
				t.st.PlacePane(t.sess.ID, id, to, nil)
			}
			held = false
			t.release()
		case ui.PointerCancel:
			held = false
			t.release()
		}
	})
	if x == 0 || y == 0 {
		el.Children(func() {
			ui.Box().Style(pill, s.Background(theme.Text4), s.Width(36-33*abs(x)), s.Height(36-33*abs(y))).Hidden(func() bool { return !hover.Get() })
		})
	}
}

func (t *strip) stretch(x, y int, dx, dy float32) session.ArrangeRect {
	f := &t.float
	g, ok := t.grid()
	if !ok {
		return f.cells
	}
	r, c := f.start, f.cells
	r.X, r.W, c.X, c.W = pull(x, dx, r.X, r.W, c.X, c.W, config.DefaultWindowWidth, g.cw, 0, g.area.W-theme.PaneGap, g.box.X, g.box.W)
	r.Y, r.H, c.Y, c.H = pull(y, dy, r.Y, r.H, c.Y, c.H, config.DefaultWindowHeight, g.ch, 0, g.area.H-theme.PaneGap, g.box.Y, g.box.H)
	f.box.Set(r)
	return c
}

func pull(side int, by, at, size float32, cell, count, least int, unit, lo, hi float32, first, total int) (float32, float32, int, int) {
	small := float32(least)*unit - theme.PaneGap
	switch {
	case side < 0:
		end := at + size
		to := min(max(at+by, min(lo, at)), end-small)
		last := cell + count
		c := min(max(cell+int(math.Round(float64((to-at)/unit))), min(first, cell)), last-least)
		return to, end - to, c, last - c
	case side > 0:
		end := max(min(at+size+by, max(hi, at+size)), at+small)
		n := max(min(count+int(math.Round(float64((end-at-size)/unit))), max(first+total-cell, count)), least)
		return at, end - at, cell, n
	}
	return at, size, cell, count
}

func (t *strip) layer(id string) int {
	r := t.res.Get()
	i := slices.Index(r.Order, id)
	if n := len(r.Order) - r.Floats; i >= n && r.Floats > 0 {
		return floatLayer + 2*(i-n)
	}
	return i + 1
}

func abs(v int) int { return max(v, -v) }
