package shell

import (
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

const (
	scratchLayer  = 920
	scratchBorder = 1.5
)

var (
	scratchPanel = s.Of(s.Position(s.Absolute), s.Radius(theme.PaneRadius+theme.PaneOuter/2), s.BorderWidth(scratchBorder), s.Overflow(s.Clip))
	scratchVeil  = s.LightDark(s.RGBA(0, 0, 0, 0.12), s.RGBA(0, 0, 0, 0.36))
)

type stageView struct {
	size       func() ui.Size
	labels     func() bool
	lineHeight func() float32
	grid       func() [2]int
	paneMenu   PaneMenu
	pip        *pip
	opts       *Options
	strip      *strip
	box        *stageView
	origin     func() ui.Point
}

func (v *stageView) boxOf(sess *store.Session) string {
	if v.opts.ScratchAway != nil && v.opts.ScratchAway() {
		return ""
	}
	return sess.Box.Get()
}

func (v *stageView) scratch(st *store.Store) {
	if v.grid == nil {
		return
	}
	ui.DynamicOn(func() string {
		if sess := st.Session(st.Selected.Get()); sess != nil {
			return v.boxOf(sess)
		}
		return ""
	}, func(id string) {
		if box := st.Session(id); box != nil {
			v.scratchBox(st, box)
		}
	})
}

func (v *stageView) scratchBox(st *store.Store, box *store.Session) {
	look := store.Scratch{Name: box.Name.Peek(), Title: box.Name.Peek()}
	if v.opts.Scratch != nil {
		look = v.opts.Scratch(look.Name)
	}
	at := ui.NewMemo(func() layout.Rect {
		g, sz := v.grid(), v.size()
		cols, rows := max(g[0], 1), max(g[1], 1)
		w, h := look.BoxCells(cols, rows)
		cw := (sz.Width - 2*theme.PaneOuter + theme.PaneGap) / float32(cols)
		ch := (sz.Height - theme.PaneOuter + theme.PaneGap) / float32(rows)
		half := float32(theme.PaneGap) / 2
		return layout.Rect{
			X: theme.PaneOuter - half + float32((cols-w)/2)*cw + half, Y: float32((rows-h)/2) * ch,
			W: max(float32(w)*cw-theme.PaneGap, 0), H: max(float32(h)*ch-theme.PaneGap, 0),
		}
	})
	inner := *v
	v.box = &inner
	ui.OnCleanup(func() {
		if v.box == &inner {
			v.box = nil
		}
	})
	inner.size = func() ui.Size {
		r := at.Get()
		return ui.Size{Width: max(r.W-2*scratchBorder, 0), Height: max(r.H-2*scratchBorder-slot.PinnedHeight, 0)}
	}
	inner.grid = v.opts.cells(inner.size)
	inner.strip = nil
	inner.origin = func() ui.Point {
		r := at.Get()
		return ui.Point{X: r.X + scratchBorder, Y: r.Y + scratchBorder + slot.PinnedHeight}
	}
	ui.Watch(inner.grid, func(g, _ [2]int) { st.SetBoxGrid(g[0], g[1]) })
	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.ZIndex(scratchLayer), theme.MotionFadeStyle()).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(scratchVeil)).OnPointer(func(e ui.PointerEvent) {
			if e.Kind != ui.PointerPress {
				return
			}
			if t := v.strip; t != nil {
				if pane := t.under(ui.Point{X: e.X - theme.PaneOuter, Y: e.Y}); pane != "" {
					st.FocusPane(st.Selected.Peek(), pane)
					t.click(pane)
					return
				}
			}
			st.HideScratch(box.ID)
		})
		ui.Column().Style(scratchPanel, lifted, s.Background(theme.Base), s.BorderColor(theme.Line2),
			s.Left(func() float32 { return at.Get().X }), s.Top(func() float32 { return at.Get().Y }),
			s.Width(func() float32 { return at.Get().W }), s.Height(func() float32 { return at.Get().H }),
		).Label("Scratch terminal " + look.Title).Children(func() {
			slot.BoxHeader(look.Title, func() { st.HideScratch(box.ID) })
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
				ui.Show(func() bool { return len(box.Panes.Get()) > 0 }, func() {
					inner.session(st, box, false, false)
				})
			})
		})
	})
}

func (t *strip) under(p ui.Point) string {
	r := t.res.Peek()
	for i, id := range slices.Backward(r.Order) {
		box, ok := r.Rects[id]
		if r.Strip != nil && i < len(r.Order)-r.Floats {
			box.X -= t.pos.Peek()
		}
		if ok && p.X >= box.X && p.X < box.X+box.W && p.Y >= box.Y && p.Y < box.Y+box.H {
			return id
		}
	}
	return ""
}
