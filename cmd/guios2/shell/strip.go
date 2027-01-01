package shell

import (
	"math"
	"runtime"
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

const (
	stripIdle    = 160 * time.Millisecond
	stripEvery   = 40 * time.Millisecond
	stripPatient = time.Second
	stripThrow   = 0.3
	stripEdge    = 48
	dragSlop     = 4
)

var (
	stripGlide = ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond}}
	stripCoast = ui.Animation{Spring: ui.SpringOptions{Duration: 700 * time.Millisecond}}
)

type axis uint8

const (
	noAxis axis = iota
	sideways
	upright
)

type strip struct {
	c    *ui.Context
	st   *store.Store
	sess *store.Session
	res  *ui.Memo[layout.Result]
	pos  *ui.Animated

	goal  float32
	cells int
	sent  time.Time
	held  bool
	way   int
	axis  axis
	heard time.Time
	queue bool
	stop  func()

	sizing *ui.Signal[string]
	width  *ui.Signal[float32]
	drag   columnDrag
	float  floatHold
	size   func() ui.Size
	stage  ui.Element
	frames map[string]ui.Element
}

func newStrip(st *store.Store, sess *store.Session) *strip {
	return &strip{c: ui.Current(), st: st, sess: sess, pos: ui.NewAnimated(0, stripGlide),
		sizing: ui.NewSignal(""), width: ui.NewSignal[float32](0), drag: newColumnDrag(), float: newFloatHold()}
}

func (t *strip) follow(res *ui.Memo[layout.Result]) {
	t.res = res
	first := true
	ui.Watch(func() layout.Strip {
		if x := res.Get().Strip; x != nil {
			return *x
		}
		return layout.Strip{}
	}, func(x, prev layout.Strip) {
		if t.sizing.Peek() != "" {
			return
		}
		if first || prev.View > 0 && prev.View != x.View {
			first = false
			t.rest(x)
			t.pos.Jump(x.Offset)
			t.pos.Stop()
			return
		}
		if !t.held {
			t.rest(x)
			t.pos.Animate(x.Offset, stripGlide)
		}
	})
	ui.Watch(t.sess.Focus.Get, func(string, string) { t.held = false })
	ui.OnCleanup(t.unschedule)
}

func (t *strip) rest(x layout.Strip) {
	t.held, t.goal, t.cells = false, x.Offset, x.Cells
	t.unschedule()
}

func (t *strip) unschedule() {
	if t.stop != nil {
		t.stop()
		t.stop = nil
	}
}

func (t *strip) now() (layout.Strip, bool) {
	x := t.res.Peek().Strip
	if x == nil {
		return layout.Strip{}, false
	}
	return *x, true
}

func (t *strip) scroll(ev ui.ScrollEvent) bool {
	x, ok := t.now()
	if !ok || x.End() <= 0 {
		return false
	}
	now := t.c.Now()
	if ev.Phase == ui.ScrollBegan || !ev.Momentum && now.Sub(t.heard) > 250*time.Millisecond {
		t.axis = noAxis
	}
	if ev.Phase == ui.ScrollEnded || ev.Phase == ui.ScrollCanceled {
		if t.axis != sideways {
			return false
		}
		t.lift(x)
		return true
	}
	dx, dy := ev.DX, ev.DY
	turned := ev.Mods&(ui.Shift|ui.Alt) != 0
	if t.axis == noAxis && (dx != 0 || dy != 0) {
		t.axis = upright
		if turned || abs32(dx) > abs32(dy) {
			t.axis = sideways
		}
	}
	t.heard = now
	if t.axis != sideways {
		return false
	}
	if turned && abs32(dy) > abs32(dx) {
		dx = dy
	}
	if dx == 0 {
		return true
	}
	if ev.Precise {
		t.held, t.way = true, sign(dx)
		t.goal = clamp32(t.pos.Peek()+dx, 0, x.End())
		t.pos.Jump(t.goal)
	} else {
		step := 8
		if r := t.st.Rules; r != nil {
			step = max(r.NiriScrollCells, 1)
			if r.NiriReverseScroll {
				step = -step
			}
		}
		if !t.held {
			t.goal = x.Offset
		}
		t.held, t.way = true, sign(dx)*sign(float32(step))
		t.goal = clamp32(t.goal+float32(sign(dx)*step)*x.Cell, 0, x.End())
		t.pos.Animate(t.goal, stripGlide)
	}
	t.push()
	t.settleIn(stripIdle)
	return true
}

func (t *strip) lift(x layout.Strip) {
	v := t.pos.Velocity()
	to := t.pos.Peek()
	coast := runtime.GOOS != "darwin" && abs32(v) > 60
	if coast {
		to += v * stripThrow
	}
	if !coast && !t.snaps() {
		t.settleIn(stripIdle)
		return
	}
	t.land(x, to, 0, coast)
}

func (t *strip) snaps() bool { return t.st.Rules != nil && t.st.Rules.NiriScrollSnap }

func (t *strip) land(x layout.Strip, to float32, way int, coast bool) {
	to = clamp32(to, 0, x.End())
	if t.snaps() {
		to = t.nearest(x, to, way)
	}
	cells := int(math.Round(float64(to / max(x.Cell, 1))))
	t.goal = min(float32(cells)*x.Cell, x.End())
	how := stripGlide
	if coast {
		how = stripCoast
	}
	t.pos.Animate(t.goal, how)
	t.push()
	t.settleIn(stripIdle)
}

func (t *strip) nearest(x layout.Strip, to float32, way int) float32 {
	best, found := x.End(), false
	for _, c := range t.res.Peek().Columns() {
		at := clamp32(c.X, 0, x.End())
		if way > 0 && at < to-1 || way < 0 && at > to+1 {
			continue
		}
		if !found || abs32(at-to) < abs32(best-to) {
			best, found = at, true
		}
	}
	return best
}

func (t *strip) push() {
	if t.queue {
		return
	}
	t.queue = true
	t.c.After(stripEvery, func() {
		t.queue = false
		t.send()
	})
}

func (t *strip) send() {
	x, ok := t.now()
	if !ok || !t.held || x.Cell <= 0 {
		return
	}
	cells := int(math.Round(float64(t.goal / x.Cell)))
	if cells == t.cells {
		return
	}
	d := cells - t.cells
	t.cells, t.sent = cells, t.c.Now()
	t.st.Arrange(proto.ArrangeParams{Session: t.sess.ID, Op: "scroll.view", Delta: d})
}

func (t *strip) settleIn(d time.Duration) {
	t.unschedule()
	t.stop = t.c.After(d, t.settle)
}

func (t *strip) settle() {
	t.stop = nil
	x, ok := t.now()
	if !ok || !t.held {
		return
	}
	if t.snaps() {
		if to := t.nearest(x, t.goal, t.way); abs32(to-t.goal) > x.Cell {
			t.land(x, t.goal, t.way, false)
			return
		}
	}
	t.send()
	if x.Cells != t.cells && t.c.Now().Sub(t.sent) < stripPatient {
		t.settleIn(stripIdle)
		return
	}
	t.rest(x)
	t.pos.Animate(x.Offset, stripGlide)
}

func (t *strip) pose(id string) (s.Attr, func() bool) {
	lift := ui.NewAnimated(0, ui.Animation{Duration: theme.MotionBase, Ease: ui.EaseOut})
	rides := ui.NewMemo(func() bool {
		r := t.res.Get()
		i := slices.Index(r.Order, id)
		return r.Strip != nil && i >= 0 && i < len(r.Order)-r.Floats
	})
	ui.Watch(rides.Get, func(on, was bool) {
		if on == was {
			return
		}
		at := t.pos.Peek()
		if !on {
			at = -at
		}
		lift.Jump(lift.Peek() + at)
		lift.Animate(0, ui.Animation{Duration: theme.MotionBase, Ease: ui.EaseOut})
	})
	moved := ui.NewMemo(func() bool { return slices.Contains(t.drag.panes.Get(), id) })
	aside := ui.NewAnimated(0, stripGlide)
	ui.Watch(func() float32 { return t.drag.shift.Get()[id] }, func(by, _ float32) {
		if by == 0 && t.drag.placed.Peek() {
			aside.Jump(0)
			aside.Stop()
			return
		}
		aside.Animate(by, stripGlide)
	})
	return ui.LivePose(func() s.Transform {
		p := s.Transform{X: lift.Get() + aside.Get()}
		if rides.Get() {
			p.X -= t.pos.Get()
		}
		if moved.Get() {
			p.X += t.drag.x.Get()
			p.Y += t.drag.y.Get()
		}
		return p
	}), moved.Get
}

func (t *strip) click(id string) {
	if r := t.st.Rules; r == nil || r.NiriClickReveals {
		t.st.RevealColumn(t.sess.ID, id)
	}
}

func (t *strip) edges() {
	columns := ui.NewMemoFunc(func() []string {
		var out []string
		for _, c := range t.res.Get().Columns() {
			out = append(out, c.Panes[0])
		}
		return out
	}, slices.Equal)
	ui.For(columns, func(id string) string { return id }, t.edge)
}

func (t *strip) edge(id string) {
	box := ui.NewMemo(func() layout.Rect { return t.res.Get().Rects[id] })
	hover := ui.NewSignal(false)
	var from, was float32
	var cell int
	pos := t.pos
	ui.Box().Style(
		s.Position(s.Absolute), s.Align(s.Center), s.Justify(s.Center), s.ZIndex(tiledBars), s.Top(0), s.Bottom(0),
		s.Left(func() float32 { b := box.Get(); return b.X + b.W - 2 }), s.Width(theme.PaneGap+4),
		s.Cursor(s.CursorResizeEW), ui.LivePose(func() s.Transform { return s.Transform{X: -pos.Get()} }),
	).Label("Resize the column").OnHover(hover.Set).OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 {
			return
		}
		switch e.Kind {
		case ui.PointerPress:
			from, was, cell = e.Window.X, box.Peek().W, 0
		case ui.PointerMove:
			x, ok := t.now()
			if !ok || was <= 0 || t.sizing.Peek() == "" && abs32(e.Window.X-from) < 2 {
				return
			}
			w := clamp32(was+e.Window.X-from, 20*x.Cell-theme.PaneGap, t.widest(x)-theme.PaneGap)
			cell = int(math.Round(float64((w + theme.PaneGap) / x.Cell)))
			t.width.Set(w)
			t.sizing.Set(id)
		case ui.PointerRelease:
			if t.sizing.Peek() == id && cell > 0 {
				t.st.Arrange(proto.ArrangeParams{Session: t.sess.ID, Op: "scroll.size", Pane: id, Delta: cell})
				t.c.After(stripPatient, func() { t.sized(id) })
			}
			was = 0
		case ui.PointerCancel:
			was = 0
			t.sized(id)
		}
	}).Children(func() {
		ui.Box().Style(pill, s.Background(theme.Text4), s.Width(3), s.Height(36)).Hidden(func() bool { return !hover.Get() && t.sizing.Get() != id })
	})
	ui.Watch(t.sess.Arrange.Get, func(*proto.Arrange, *proto.Arrange) {
		if was == 0 {
			t.sized(id)
		}
	})
}

func (t *strip) sized(id string) {
	if t.sizing.Peek() != id {
		return
	}
	t.sizing.Set("")
	if x, ok := t.now(); ok {
		t.rest(x)
		t.pos.Animate(x.Offset, stripGlide)
	}
}

func (t *strip) widest(x layout.Strip) float32 {
	most := 90
	if r := t.st.Rules; r != nil && r.ScrollColumnMax > 0 {
		most = r.ScrollColumnMax
	}
	return x.View * float32(most) / 100
}

func abs32(v float32) float32 { return max(v, -v) }

func clamp32(v, lo, hi float32) float32 { return min(max(v, lo), hi) }

func sign(v float32) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}
