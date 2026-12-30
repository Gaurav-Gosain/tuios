package shell

import (
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

var (
	stageHost  = s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip))
	stageStyle = s.Of(s.Position(s.Absolute), s.Left(theme.PaneOuter), s.Top(0), s.Right(theme.PaneOuter), s.Bottom(theme.PaneOuter))
	wsForward  = s.Of(
		ui.Animate(&ui.Transition{
			Animation:    ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut},
			ExitDuration: 120 * time.Millisecond,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.X(24)),
		s.Exit(s.Opacity(0), s.X(-18)),
	)
	wsBackward = s.Of(
		ui.Animate(&ui.Transition{
			Animation:    ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut},
			ExitDuration: 120 * time.Millisecond,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.X(-24)),
		s.Exit(s.Opacity(0), s.X(18)),
	)
	paneBox = s.Of(s.Position(s.Absolute), s.Radius(theme.PaneRadius), s.BorderWidth(1), s.Overflow(s.Clip),
		ui.Animate(&ui.Transition{
			Animation:    ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut},
			ExitDuration: 130 * time.Millisecond,
			Opacity:      true,
			Pose:         true,
		}),
		s.Enter(s.Opacity(0), s.Scale(0.95)),
		s.Exit(s.Opacity(0), s.Scale(0.95)))
	empty = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.FontSize(13))
	pill  = s.Of(s.Radius(1.5))
)

type stageKey struct {
	session   string
	workspace int
}

func stage(st *store.Store, size func() ui.Size, start func()) {
	var prev stageKey
	ui.Box().Style(stageHost).Children(func() {
		ui.DynamicOn(func() stageKey {
			id := st.Selected.Get()
			sess := st.Session(id)
			if sess == nil {
				return stageKey{session: id}
			}
			return stageKey{session: id, workspace: sess.Workspace.Get()}
		}, func(k stageKey) {
			sameSession := prev.session != "" && prev.session == k.session && prev.workspace != k.workspace
			forward := k.workspace >= prev.workspace
			prev = k
			sess := st.Session(k.session)
			if sess == nil && start != nil {
				ui.Show(func() bool { return st.Conn.Get().Phase == store.Connected }, start)
				return
			}
			if sess == nil {
				ui.Column().Style(empty, s.TextColor(theme.Text3)).Children(func() {
					ui.Text(func() string {
						if st.Conn.Get().Phase == store.Connected {
							return "There are no sessions."
						}
						return ""
					})
				})
				return
			}
			sessionStage(st, sess, size, sameSession, forward)
		})
	})
}

func sessionStage(st *store.Store, sess *store.Session, size func() ui.Size, animateWS, forward bool) {
	c := ui.Current()
	res := ui.NewMemoFunc(func() layout.Result {
		sz := size()
		return layout.Compute(layout.Input{
			Tree: sess.Layout.Get(), Panes: sess.Panes.Get(), Focus: sess.Focus.Get(), Zoomed: sess.Zoomed.Get(),
			Arrange: sess.Arrange.Get(), W: max(sz.Width-2*theme.PaneOuter, 0), H: max(sz.Height-theme.PaneOuter, 0), Gap: theme.PaneGap, Outer: 0,
		})
	}, layout.Result.Equal)
	paths := ui.NewMemoFunc(func() []string {
		var out []string
		for _, sp := range res.Get().Splits {
			out = append(out, sp.Path)
		}
		return out
	}, slices.Equal)
	motion := s.Of()
	if animateWS {
		motion = wsForward
		if !forward {
			motion = wsBackward
		}
	}
	ui.Box().Style(stageStyle, motion, s.When(func() bool { return c.Preferences().ReduceMotion }, ui.Animate(nil))).Children(func() {
		ui.For(sess.Panes, func(id string) string { return id }, func(id string) {
			paneSlot(st, sess, id, res)
		})
		ui.For(paths, func(p string) string { return p }, func(path string) {
			splitBar(st, sess, path, res)
		})
		ui.Show(func() bool { return res.Get().Master != nil }, func() {
			masterBar(st, sess, res)
		})
	})
}

func paneSlot(st *store.Store, sess *store.Session, id string, res *ui.Memo[layout.Result]) {
	p := st.Pane(id)
	if p == nil {
		return
	}
	c := ui.Current()
	var last layout.Rect
	rect := ui.NewMemo(func() layout.Rect {
		if r, ok := res.Get().Rects[id]; ok {
			last = r
			return r
		}
		return last
	})
	hidden := ui.NewMemo(func() bool {
		if _, ok := res.Get().Rects[id]; ok {
			return false
		}
		return slices.Contains(sess.Panes.Get(), id)
	})
	z := ui.NewMemo(func() int { return slices.Index(res.Get().Order, id) + 1 })
	focused := ui.NewMemo(func() bool { return sess.Focus.Get() == id })
	ui.Column().Style(paneBox,
		s.When(func() bool { return c.Preferences().ReduceMotion }, ui.Animate(nil)),
		s.Left(func() float32 { return rect.Get().X }),
		s.Top(func() float32 { return rect.Get().Y }),
		s.Width(func() float32 { return rect.Get().W }),
		s.Height(func() float32 { return rect.Get().H }),
		s.ZIndex(z.Get),
		s.Background(theme.Pane),
		s.BorderWidth(func() float32 {
			if focused.Get() {
				return 1.5
			}
			return 1
		}),
		s.BorderColor(func() s.Color {
			if focused.Get() {
				return theme.FocusLine()
			}
			return theme.Line()
		}),
	).Hidden(func() bool { return hidden.Get() }).
		Label(p.Title).
		OnPressInside(func() {
			if !focused.Peek() {
				st.FocusPane(sess.ID, id)
			}
		}).
		Children(func() {
			slot.FuncFor(slot.KindOf(p.Data.Peek()))(slot.Pane{
				Pane: p, Session: sess, Store: st, Focused: focused, Rect: rect,
			})
		})
}

func splitBar(st *store.Store, sess *store.Session, path string, res *ui.Memo[layout.Result]) {
	sp := ui.NewMemoFunc(func() layout.Split {
		for _, x := range res.Get().Splits {
			if x.Path == path {
				return x
			}
		}
		return layout.Split{}
	}, func(a, b layout.Split) bool { return a == b })
	hover := ui.NewSignal(false)
	var start layout.Split
	var from float32
	drag := func(at ui.Point) float64 {
		d := at.Y - from
		if start.Row {
			d = at.X - from
		}
		if start.Span <= 0 {
			return start.Ratio
		}
		return layout.Ratio(start.Ratio + float64(d/start.Span))
	}
	ui.Box().Style(
		s.Position(s.Absolute), s.Align(s.Center), s.Justify(s.Center), s.ZIndex(1000),
		s.Left(func() float32 { return sp.Get().Bar.X }),
		s.Top(func() float32 { return sp.Get().Bar.Y }),
		s.Width(func() float32 { return sp.Get().Bar.W }),
		s.Height(func() float32 { return sp.Get().Bar.H }),
		s.Cursor(func() s.CursorShape {
			if sp.Get().Row {
				return s.CursorResizeEW
			}
			return s.CursorResizeNS
		}),
	).Label("Resize the panes").OnHover(hover.Set).OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			start = sp.Peek()
			from = e.Window.Y
			if start.Row {
				from = e.Window.X
			}
			if e.Clicks == 2 {
				st.EndDrag(sess.ID, start, 0.5)
			}
		case ui.PointerMove:
			if start.Span > 0 {
				st.DragSplit(sess.ID, path, drag(e.Window))
			}
		case ui.PointerRelease, ui.PointerCancel:
			if start.Span > 0 && e.Clicks < 2 {
				st.EndDrag(sess.ID, start, drag(e.Window))
			}
			start = layout.Split{}
		}
	}).Children(func() {
		ui.Box().Style(pill, s.Background(theme.Text4),
			s.Width(func() float32 {
				if sp.Get().Row {
					return 3
				}
				return 36
			}),
			s.Height(func() float32 {
				if sp.Get().Row {
					return 36
				}
				return 3
			}),
		).Hidden(func() bool { return !hover.Get() })
	})
}

func masterBar(st *store.Store, sess *store.Session, res *ui.Memo[layout.Result]) {
	m := ui.NewMemoFunc(func() layout.Master {
		if x := res.Get().Master; x != nil {
			return *x
		}
		return layout.Master{}
	}, func(a, b layout.Master) bool { return a == b })
	var start layout.Master
	var from float32
	ui.Box().Style(
		s.Position(s.Absolute), s.ZIndex(1000),
		s.Left(func() float32 { return m.Get().Bar.X }),
		s.Top(func() float32 { return m.Get().Bar.Y }),
		s.Width(func() float32 { return m.Get().Bar.W }),
		s.Height(func() float32 { return m.Get().Bar.H }),
		s.Cursor(func() s.CursorShape {
			if m.Get().Vertical {
				return s.CursorResizeEW
			}
			return s.CursorResizeNS
		}),
	).Label("Resize the masters").OnPointer(func(e ui.PointerEvent) {
		pos := e.Window.Y
		if m.Peek().Vertical {
			pos = e.Window.X
		}
		switch e.Kind {
		case ui.PointerPress:
			start, from = m.Peek(), pos
		case ui.PointerRelease:
			if start.Span > 0 {
				st.SetMasterShare(sess.ID, start, start.Share+float64((pos-from)/start.Span))
			}
			start = layout.Master{}
		case ui.PointerCancel:
			start = layout.Master{}
		}
	})
}
