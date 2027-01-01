package shell

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

var (
	stageHost  = s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip))
	stageStyle = s.Of(s.Position(s.Absolute), s.Left(theme.PaneOuter), s.Top(0), s.Right(theme.PaneOuter), s.Bottom(theme.PaneOuter))
	paneBox    = s.Of(s.Position(s.Absolute), s.Radius(theme.PaneRadius), s.BorderWidth(1), s.Overflow(s.Clip))
	empty      = s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.FontSize(13.5))
	emptyBtn   = s.Of(s.Height(34), s.Padding(0, 14), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.FontSize(13), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer))
	pill       = s.Of(s.Radius(1.5))
	lifted     = s.Of(s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: s.LightDark(s.RGBA(0, 0, 0, 0.16), s.RGBA(0, 0, 0, 0.4))}))
	paneBadge  = s.Of(s.Position(s.Absolute), s.Top(38), s.Left(12), s.MinWidth(32), s.Height(32), s.Padding(0, 10), s.Radius(8),
		s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1), s.FontSize(15), s.FontWeight(s.Semibold), s.FontFeatures("tnum"))
)

type stageKey struct {
	session   string
	workspace int
	empty     bool
	waiting   string
	returning bool
}

func (v *stageView) stage(st *store.Store) {
	start := v.opts.Empty
	var prev stageKey
	ui.Box().Style(stageHost).Children(func() {
		v.pip.view(v.size, v.grid)
		v.scratch(st)
		ui.Show(func() bool { return st.OpeningSession.Get() != "" }, func() {
			ui.Row().Style(s.Position(s.Absolute), s.Top(12), s.Left(24), s.ZIndex(1200), s.Background(theme.Raised), s.BorderColor(theme.Line2), s.BorderWidth(1), s.Radius(8), s.Padding(9, 14), s.MaxWidth(s.Percent(85)), theme.MotionRevealStyle()).Children(func() {
				ui.Text(func() string { return "Opening " + st.OpeningSession.Get() + "…" }).Style(s.FontSize(13), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(theme.Text))
			})
		})
		ui.DynamicOn(func() stageKey {
			id := st.Selected.Get()
			sess := st.Session(id)
			if sess == nil {
				return stageKey{session: id, waiting: st.WaitingHost.Get(), returning: st.Restoring.Get()}
			}
			return stageKey{session: id, workspace: sess.Workspace.Get(), empty: len(sess.Panes.Get()) == 0}
		}, func(k stageKey) {
			sameSession := prev.session != "" && prev.session == k.session && prev.workspace != k.workspace
			forward := k.workspace >= prev.workspace
			prev = k
			sess := st.Session(k.session)
			if k.waiting != "" || k.returning {
				ui.Column().Style(empty, s.TextColor(theme.Text2)).Children(func() {
					title := "Lost the connection to " + k.waiting + "."
					if k.returning {
						title = "Waiting for the last session."
						if k.waiting != "" {
							title = "Waiting for " + k.waiting + "."
						}
					}
					ui.Text(title).Style(s.FontWeight(s.Medium))
					ui.Text("Wait for the session to return or choose another session.")
					ui.ButtonBase().Style(emptyBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk)).
						Label("Stop waiting").OnClick(st.StopWaiting).Children(func() { ui.Text("Stop waiting") })
				})
				return
			}
			if sess == nil && start != nil {
				ui.Show(func() bool { return st.Conn.Get().Phase == store.Connected }, start)
				return
			}
			if sess == nil {
				ui.Show(func() bool { return st.Conn.Get().Phase == store.Connected }, func() {
					ui.Column().Style(empty, s.TextColor(theme.Text2)).Children(func() {
						ui.Text("No sessions yet.").Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(theme.Text2))
						ui.ButtonBase().Style(emptyBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk)).
							Label("New session").OnClick(func() { st.CreateSession(proto.CreateParams{}, nil) }).
							Children(func() { ui.Text("New session") })
					})
				})
				return
			}
			if k.empty {
				ui.Column().Style(stageStyle, empty, s.Radius(theme.PaneRadius), s.Background(theme.Pane), s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
					ui.Text(func() string {
						for _, w := range sess.Workspaces.Get() {
							if w.N != sess.Workspace.Get() && w.Panes > 0 {
								return "This workspace has no windows."
							}
						}
						return "This session has no windows."
					}).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(theme.Text2))
					ui.ButtonBase().Style(emptyBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk)).
						Label("New window").OnClick(func() { st.Split(sess.ID, "", "") }).
						Children(func() { ui.Text("New window") })
				})
				return
			}
			v.session(st, sess, sameSession, forward)
		})
	})
}

func (v *stageView) session(st *store.Store, sess *store.Session, animateWS, forward bool) {
	size, grid, lineHeight := v.size, v.grid, v.lineHeight
	strip := newStrip(st, sess)
	strip.size = func() ui.Size {
		sz := size()
		return ui.Size{Width: max(sz.Width-2*theme.PaneOuter, 0), Height: max(sz.Height-theme.PaneOuter, 0)}
	}
	res := ui.NewMemoFunc(func() layout.Result {
		sz := size()
		in := layout.Input{
			Tree: sess.Layout.Get(), Panes: sess.Panes.Get(), Focus: sess.Focus.Get(), Zoomed: sess.Zoomed.Get(),
			Arrange: sess.Arrange.Get(), W: max(sz.Width-2*theme.PaneOuter, 0), H: max(sz.Height-theme.PaneOuter, 0), Gap: theme.PaneGap, Outer: 0,
		}
		if grid != nil {
			cells := grid()
			in.Cols, in.Rows = cells[0], cells[1]
		}
		line := float32(19)
		if lineHeight != nil {
			line = lineHeight()
		}
		r := fitPreview(in, sess.PendingSplit.Get(), line)
		if id := strip.float.id.Get(); id != "" {
			r = r.Hold(id, strip.float.box.Get())
		}
		if id := strip.sizing.Get(); id != "" {
			r = r.Widen(id, strip.width.Get())
		}
		return r
	}, layout.Result.Equal)
	strip.follow(res)
	v.pip.over(sess, res, v.origin)
	v.strip = strip
	ui.OnCleanup(func() {
		if v.strip == strip {
			v.strip = nil
		}
	})
	strip.watchDrag()
	c := ui.Current()
	ui.Watch(sess.PendingSplit.Get, func(p, _ *proto.CreateParams) {
		if p != nil {
			c.After(10*time.Second, func() {
				st.CancelSplit(sess, p)
			})
		}
	})
	paths := ui.NewMemoFunc(func() []string {
		var out []string
		for _, sp := range res.Get().Splits {
			out = append(out, sp.Path)
		}
		return out
	}, slices.Equal)
	motion := s.Of()
	if animateWS {
		motion = theme.MotionWorkspaceStyle(forward)
	}
	initialPanes := make(map[string]bool)
	if animateWS {
		for _, id := range sess.Panes.Peek() {
			initialPanes[id] = true
		}
	}
	previewing := false
	ui.Watch(sess.PendingSplit.Get, func(p, _ *proto.CreateParams) {
		if p != nil {
			previewing = true
		}
	})
	strip.frames = map[string]ui.Element{}
	strip.stage = ui.Box().Style(stageStyle, motion).OnScroll(strip.scroll)
	strip.stage.Children(func() {
		ui.For(sess.Panes, func(id string) string { return id }, func(id string) {
			v.pane(st, sess, id, res, strip, !initialPanes[id] && !previewing)
			previewing = false
			delete(initialPanes, id)
		})
		type overlays struct{ preview, page, master, strip, mark, floats bool }
		ui.DynamicOn(func() overlays {
			r := res.Get()
			return overlays{r.Preview.W > 0, r.PageSize > 0, r.Master != nil, r.Strip != nil, strip.drag.mark.Get().W > 0, r.Floats > 0}
		}, func(show overlays) {
			if show.preview {
				ui.Column().Style(paneBox, s.Background(theme.Pane), s.BorderWidth(1.5), s.BorderColor(theme.FocusLine), s.TextColor(theme.Text3),
					s.Left(func() float32 { return res.Get().Preview.X }), s.Top(func() float32 { return res.Get().Preview.Y }),
					s.Width(func() float32 { return res.Get().Preview.W }), s.Height(func() float32 { return res.Get().Preview.H }),
					s.FontSize(12), s.ZIndex(999)).Children(func() {
					title := "shell"
					if pending := sess.PendingSplit.Peek(); pending != nil {
						if target := st.Pane(pending.Split); target != nil {
							src := target.Data.Peek()
							d := proto.Pane{Dir: src.WorkDir()}
							if pending.Dir != "" {
								d.Dir = pending.Dir
							}
							title = d.PaneName()
						}
					}
					slot.Header(slot.Pane{Pane: &store.Pane{Title: ui.NewSignal(title)}, Session: sess, Store: st, Focused: ui.NewSignal(true), Rect: ui.NewMemo(func() layout.Rect { return res.Get().Preview })})
					ui.Text("Opening the pane.").Style(s.Margin(14))
				})
			}
			if show.page {
				compact := func() bool { return size().Width-2*theme.PaneOuter < 280 }
				ui.Row().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(layout.PageBar), s.Justify(s.Center), s.Align(s.Center), s.Gap(12), s.FontSize(13), s.TextColor(theme.Text2)).Children(func() {
					button := func(name, arrow string, delta int) {
						ui.ButtonBase().Style(s.Padding(5, 10), s.Radius(6), s.Background(theme.Pane), s.TextColor(theme.AccentText)).Label(name).OnClick(func() {
							r, ids := res.Peek(), sess.Panes.Peek()
							if len(ids) == 0 || r.PageSize == 0 {
								return
							}
							i := r.First + delta*r.PageSize
							if i < 0 {
								i = (len(ids) - 1) / r.PageSize * r.PageSize
							}
							if i >= len(ids) {
								i = 0
							}
							st.FocusPane(sess.ID, ids[i])
						}).Tooltip(name).Children(func() {
							ui.Text(func() string {
								if compact() {
									return arrow
								}
								return name
							})
						})
					}
					button("Previous", "‹", -1)
					ui.Text(func() string {
						r := res.Get()
						total := len(sess.Panes.Get())
						if r.Preview.W > 0 {
							total++
						}
						if len(r.Order) == 1 {
							return fmt.Sprintf("%d of %d", r.First+1, total)
						}
						if compact() {
							return fmt.Sprintf("%d–%d of %d", r.First+1, r.First+len(r.Order), total)
						}
						return fmt.Sprintf("Panes %d–%d of %d", r.First+1, r.First+len(r.Order), total)
					}).Style(s.SingleLine(true))
					button("Next", "›", 1)
				})
			}
			if show.master {
				masterBar(st, sess, res)
			}
			if show.strip {
				strip.edges()
			}
			if show.mark {
				strip.marker()
			}
			if show.floats {
				strip.grips()
			}
		})
		ui.For(paths, func(p string) string { return p }, func(path string) {
			splitBar(st, sess, path, res)
		})
	})
}

func splitPreview(in layout.Input, p *proto.CreateParams) layout.Result { return fitPreview(in, p, 19) }

func fitPreview(in layout.Input, p *proto.CreateParams, line float32) layout.Result {
	if p == nil || !slices.Contains(in.Panes, p.Split) {
		return layout.Fit(in, layout.Compute(in), line)
	}
	const next = "__opening__"
	in.Zoomed = ""
	base := layout.Compute(in)
	in.Focus = next
	in.Panes = append(slices.Clone(in.Panes), next)
	var r layout.Result
	if in.Arrange != nil && (base.Strip != nil || slices.Index(base.Order, p.Split) >= len(base.Order)-base.Floats) {
		return base
	} else if target, ok := base.Rects[p.Split]; in.Arrange != nil && ok {
		pair := layout.Input{Panes: []string{p.Split, next}, W: target.W, H: target.H, Gap: in.Gap}
		pair.Tree = pair.Tree.Split(p.Split, next, p.Direction, p.Ratio)
		r = base
		for id, box := range layout.Compute(pair).Rects {
			box.X += target.X
			box.Y += target.Y
			r.Rects[id] = box
		}
		r.Order = append(r.Order, next)
		r.Master = nil
	} else {
		if in.Tree == nil {
			in.Tree = &proto.Layout{Pane: p.Split}
		}
		if p.Direction == "root_right" || p.Direction == "root_down" {
			in.Tree = &proto.Layout{Row: p.Direction == "root_right", Ratio: 0.5, A: in.Tree, B: &proto.Layout{Pane: next}}
		} else {
			in.Tree = in.Tree.Split(p.Split, next, p.Direction, p.Ratio)
		}
		in.Arrange = nil
		r = layout.Compute(in)
	}
	r = layout.Fit(in, r, line)
	r.Preview = r.Rects[next]
	delete(r.Rects, next)
	r.Splits = nil
	return r
}

func (v *stageView) pane(st *store.Store, sess *store.Session, id string, res *ui.Memo[layout.Result], strip *strip, animateEnter bool) {
	labels, paneMenu := v.labels, v.paneMenu
	p := st.Pane(id)
	if p == nil {
		return
	}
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
	z := ui.NewMemo(func() int { return strip.layer(id) })
	focused := ui.NewMemo(func() bool { return sess.Focus.Get() == id && sess.PendingSplit.Get() == nil && v.boxOf(sess) == "" })
	still := func() bool {
		return st.IsDragging(sess.ID) || sess.PendingSplit.Get() != nil || strip.sizing.Get() != "" || strip.drag.placed.Get() || strip.float.id.Get() != ""
	}
	paneMotion := theme.MotionPaneSteadyStyle(still)
	if animateEnter {
		paneMotion = theme.MotionPaneStyle(still)
	}
	pose, moved := strip.pose(id)
	kind := slot.KindOf(p.Data.Peek())
	above := func() bool { return z.Get() >= floatLayer }
	frame := ui.Column()
	strip.frames[id] = frame
	frame.Style(paneBox,
		paneMotion, pose,
		s.Left(func() float32 { return rect.Get().X }),
		s.Top(func() float32 { return rect.Get().Y }),
		s.Width(func() float32 { return rect.Get().W }),
		s.Height(func() float32 { return rect.Get().H }),
		s.ZIndex(func() int {
			if moved() || strip.lifted(id) {
				return dragLayer
			}
			return z.Get()
		}),
		s.Background(theme.Pane),
		s.BorderWidth(1.5),
		s.BorderColor(func() s.Color {
			if focused.Get() {
				return theme.FocusLine()
			}
			if above() {
				return theme.Line2()
			}
			return theme.Line()
		}),
		s.Dynamic(func() s.Attr {
			if above() {
				return lifted
			}
			return s.Attr{}
		}),
	).Hidden(func() bool { return hidden.Get() }).
		Label(p.Title).
		OnPressInside(func() {
			if !focused.Peek() {
				st.FocusPane(sess.ID, id)
				if kind != slot.Terminal {
					st.RevealColumn(sess.ID, id)
				}
			}
		}).
		Children(func() {
			slot.FuncFor(kind)(slot.Pane{
				Pane: p, Session: sess, Store: st, Focused: focused, Rect: rect,
				Scroll: strip.scroll, DragTitle: func(e ui.PointerEvent) { strip.title(id, e) }, Click: func() { strip.click(id) },
				Menu: func(m *ui.Menu) {
					if paneMenu != nil {
						paneMenu(m, sess.ID, id)
					}
				},
			})
			if labels != nil {
				ui.Show(labels, func() {
					ui.Box().Style(paneBadge, s.Background(theme.Accent), s.BorderColor(theme.Line2), s.TextColor(theme.AccentInk), s.ZIndex(50)).
						Children(func() {
							ui.Text(func() string {
								idx := slices.Index(sess.Panes.Get(), id)
								if idx < 0 {
									return ""
								}
								if idx == 9 {
									return "0"
								}
								return strconv.Itoa(idx + 1)
							}).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(theme.AccentInk))
						})
				})
			}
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
		s.Position(s.Absolute), s.Align(s.Center), s.Justify(s.Center), s.ZIndex(tiledBars),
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
		s.Position(s.Absolute), s.ZIndex(tiledBars),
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
