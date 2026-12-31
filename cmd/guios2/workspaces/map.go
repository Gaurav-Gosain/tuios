package workspaces

import (
	"slices"
	"strconv"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// MapWidth and MapHeight are the size of a Folio workspace map in the sidebar.
const (
	MapWidth  float32 = 42
	MapHeight float32 = 26
)

// MapCell is one pane rectangle in a workspace map.
type MapCell struct {
	Rect    layout.Rect
	Status  proto.Status
	Focused bool
}

// MapCells computes the miniature pane rectangles of w at size width by height.
func MapCells(w proto.Workspace, width, height float32) []MapCell {
	paneIDs := w.PaneIDs
	tree := w.Layout
	if len(paneIDs) == 0 && w.Panes > 0 {
		paneIDs, tree = syntheticLayout(w.Panes)
	} else if tree == nil && len(paneIDs) > 1 {
		tree = balancedTree(paneIDs)
	}
	if len(paneIDs) == 0 {
		return nil
	}
	res := layout.Picture(layout.Input{
		Tree:  tree,
		Panes: paneIDs,
		Focus: w.Focus,
		W:     width,
		H:     height,
		Gap:   2,
		Outer: 0,
	})
	out := make([]MapCell, 0, len(res.Order))
	for _, id := range res.Order {
		r, ok := res.Rects[id]
		if !ok {
			continue
		}
		st := proto.Idle
		if w.PaneStatus != nil {
			st = w.PaneStatus[id]
		}
		out = append(out, MapCell{
			Rect:    r,
			Status:  st,
			Focused: w.Focus != "" && id == w.Focus,
		})
	}
	return out
}

func syntheticLayout(n int) ([]string, *proto.Layout) {
	if n <= 1 {
		return []string{"p1"}, nil
	}
	ids := make([]string, n)
	for i := range n {
		ids[i] = "p" + strconv.Itoa(i+1)
	}
	return ids, balancedTree(ids)
}

func balancedTree(ids []string) *proto.Layout {
	n := len(ids)
	if n <= 1 {
		return nil
	}
	if n == 2 {
		return &proto.Layout{Row: true, Ratio: 0.55, A: &proto.Layout{Pane: ids[0]}, B: &proto.Layout{Pane: ids[1]}}
	}
	right := &proto.Layout{Pane: ids[1]}
	for i := 2; i < n; i++ {
		right = &proto.Layout{Row: false, Ratio: 0.5, A: right, B: &proto.Layout{Pane: ids[i]}}
	}
	return &proto.Layout{Row: true, Ratio: 0.55, A: &proto.Layout{Pane: ids[0]}, B: right}
}

func sameMapCells(a, b []MapCell) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func paintWorkspaceMap(p *ui.Painter, r ui.Rect, cells []MapCell, active bool) {
	l, d := theme.Palettes(theme.Hue.Peek())
	pick := func(fn func(*theme.Palette) s.Color) s.Color { return s.LightDark(fn(&l), fn(&d)) }
	if len(cells) == 0 {
		p.Fill(r, pick(func(pal *theme.Palette) s.Color { return pal.Fill }), 3)
		p.Border(r, pick(func(pal *theme.Palette) s.Color { return pal.Line2 }), 1, 3)
		return
	}
	for _, c := range cells {
		cr := ui.Rect{X: r.X + c.Rect.X, Y: r.Y + c.Rect.Y, W: c.Rect.W, H: c.Rect.H}
		fillCol, borderCol, lineCol := mapCellColors(c, active, pick)
		p.Fill(cr, fillCol, 2.5)
		p.Border(cr, borderCol, 1, 2.5)
		drawContentLines(p, cr, lineCol)
	}
}

func mapCellColors(c MapCell, active bool, pick func(func(*theme.Palette) s.Color) s.Color) (fill, border, line s.Color) {
	switch {
	case c.Status == proto.Waiting:
		return pick(func(pal *theme.Palette) s.Color { return pal.NeedSoft }),
			pick(func(pal *theme.Palette) s.Color { return pal.Need }),
			pick(func(pal *theme.Palette) s.Color { return pal.Need.Alpha(0.55) })
	case c.Status == proto.Failed:
		return pick(func(pal *theme.Palette) s.Color { return pal.ErrSoft }),
			pick(func(pal *theme.Palette) s.Color { return pal.Err }),
			pick(func(pal *theme.Palette) s.Color { return pal.Err.Alpha(0.55) })
	case c.Focused && active:
		return pick(func(pal *theme.Palette) s.Color { return pal.AccentSoft }),
			pick(func(pal *theme.Palette) s.Color { return pal.Accent }),
			pick(func(pal *theme.Palette) s.Color { return pal.Accent.Alpha(0.55) })
	case c.Status == proto.Working:
		return pick(func(pal *theme.Palette) s.Color { return pal.AccentSoft }),
			pick(func(pal *theme.Palette) s.Color { return pal.Work.Alpha(0.75) }),
			pick(func(pal *theme.Palette) s.Color { return pal.Work.Alpha(0.50) })
	default:
		return pick(func(pal *theme.Palette) s.Color { return pal.Fill }),
			pick(func(pal *theme.Palette) s.Color { return pal.Line2 }),
			pick(func(pal *theme.Palette) s.Color { return pal.Text4.Alpha(0.45) })
	}
}

func drawContentLines(p *ui.Painter, cr ui.Rect, col s.Color) {
	if cr.W < 8 || cr.H < 7 {
		return
	}
	padX, padY := float32(2.5), float32(2.5)
	availW := cr.W - 2*padX
	if availW < 3 {
		return
	}
	ratios := [3]float32{0.72, 0.48, 0.62}
	for i, ratio := range ratios {
		y := cr.Y + padY + float32(i)*3
		if y+1.2 > cr.Y+cr.H-2 {
			break
		}
		p.Fill(ui.Rect{X: cr.X + padX, Y: y, W: availW * ratio, H: 1.2}, col, 0.6)
	}
}

var (
	sideHeader  = s.Of(s.Direction(s.Horizontal), s.Height(24), s.Padding(0, 4, 0, 10), s.Margin(12, 0, 4, 0), s.Align(s.Center), s.NoShrink(true))
	sideHeadTxt = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.Grow(1), s.SingleLine(true))
	sideAddBtn  = s.Of(s.Width(22), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)))
	sideAddIcon = s.Of(s.Width(13), s.Height(13))
	sideList    = s.Of(s.Width(s.Fill), s.Gap(4), s.NoShrink(true))
	sideRow     = s.Of(s.Direction(s.Horizontal), s.Height(40), s.Padding(0, 8), s.Gap(9), s.Align(s.Center), s.Radius(8), s.BorderWidth(1), s.Cursor(s.CursorPointer))
	mapBox      = s.Of(s.Width(MapWidth), s.Height(MapHeight), s.NoShrink(true))
	sideTextCol = s.Of(s.Grow(1), s.MinWidth(0), s.Gap(1))
	sideName    = s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.SingleLine(true), s.Ellipsis("…"))
	sideCount   = s.Of(s.FontSize(11), s.SingleLine(true), s.FontFeatures("tnum"))
	sideKeyCap  = s.Of(s.Width(20), s.Height(20), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.FontSize(11), s.FontWeight(s.Medium), s.FontFeatures("tnum"), s.NoShrink(true), s.BorderWidth(1))
)

// SidebarSection renders the Folio workspace maps for the selected session
// inside the sidebar. It hides when the session has fewer than two workspaces.
func SidebarSection(st *store.Store, o Options) {
	ui.DynamicOn(st.Selected.Get, func(id string) {
		sess := st.Session(id)
		if sess == nil {
			return
		}
		sidebarSection(st, sess, o)
	})
}

func sidebarSection(st *store.Store, sess *store.Session, o Options) {
	nums := ui.NewMemoFunc(func() []int {
		ws := sess.Workspaces.Get()
		out := make([]int, len(ws))
		for i, w := range ws {
			out[i] = w.N
		}
		return out
	}, slices.Equal)
	free := ui.NewMemo(func() int { return Free(sess.Workspaces.Get(), sess.Workspace.Get()) })
	ui.Show(func() bool { return len(nums.Get()) >= 2 }, func() {
		ui.Row().Style(sideHeader).Children(func() {
			ui.Text("Workspaces").Style(sideHeadTxt, s.TextColor(theme.Text3))
			ui.Show(func() bool { return free.Get() > 0 }, func() {
				ui.Box().Style(sideAddBtn, s.TextColor(theme.Text3)).Focusable().Role(ui.RoleButton).Label(locales.WorkspaceNew()).Tooltip(locales.WorkspaceNewTip()).
					OnClick(func() {
						if n := free.Peek(); n > 0 {
							st.ShowWorkspace(sess.ID, n)
						}
					}).
					Children(func() { ui.Icon(plusIcon).Style(sideAddIcon) })
			})
		})
		ui.Column().Style(sideList).Children(func() {
			ui.For(nums, func(n int) int { return n }, func(n int) {
				sidebarWorkspaceRow(st, sess, n, o)
			})
		})
	})
}

func liveWorkspace(st *store.Store, sess *store.Session, n int) proto.Workspace {
	w := proto.Workspace{N: n}
	for _, x := range sess.Workspaces.Get() {
		if x.N == n {
			w = x
			break
		}
	}
	if sess.Workspace.Get() == n {
		panes := sess.Panes.Get()
		w.Panes = len(panes)
		w.PaneIDs = panes
		w.Layout = sess.Layout.Get()
		w.Focus = sess.Focus.Get()
		w.PaneStatus = make(map[string]proto.Status, len(panes))
		for _, pid := range panes {
			if p := st.Pane(pid); p != nil {
				w.PaneStatus[pid] = p.Status.Get()
			}
		}
	}
	return w
}

func sidebarWorkspaceRow(st *store.Store, sess *store.Session, n int, o Options) {
	w := ui.NewMemoFunc(func() proto.Workspace { return liveWorkspace(st, sess, n) }, proto.SameWorkspace)
	shown := ui.NewMemo(func() bool { return sess.Workspace.Get() == n })
	cells := ui.NewMemoFunc(func() []MapCell { return MapCells(w.Get(), MapWidth, MapHeight) }, sameMapCells)
	hovered := ui.NewSignal(false)
	over := ui.NewSignal(false)
	ui.Row().Style(sideRow,
		s.Background(func() s.Color {
			switch {
			case over.Get():
				return theme.AccentSoft()
			case shown.Get():
				return theme.SessionCard()
			case hovered.Get():
				return theme.Fill()
			}
			return s.Transparent
		}),
		s.BorderColor(func() s.Color {
			if over.Get() {
				return theme.AccentLine()
			}
			return s.Transparent
		}),
	).Focusable().Role(ui.RoleButton).
		Label(func() string { return "Workspace " + Name(w.Get()) }).
		OnHover(hovered.Set).
		OnClick(func() {
			if !shown.Peek() {
				st.ShowWorkspace(sess.ID, n)
			}
		}).
		OnDragOver(func(d PaneDrag, in bool) { over.Set(in && d.Session == sess.ID && !shown.Peek()) }).
		OnDrop(func(d PaneDrag, _ ui.Point) {
			over.Set(false)
			if d.Session == sess.ID && !shown.Peek() && o.MovePane != nil {
				o.MovePane(sess.ID, d.Pane, n)
			}
		}).
		Children(func() {
			var box ui.Element
			ui.Box().Ref(&box).Style(mapBox).Draw(func(p *ui.Painter, r ui.Rect) {
				paintWorkspaceMap(p, r, cells.Peek(), shown.Peek())
			})
			ui.Effect(func() {
				cells.Get()
				shown.Get()
				theme.Hue.Get()
				theme.AccentHue.Get()
				box.Repaint()
			})
			ui.Column().Style(sideTextCol).Children(func() {
				ui.Text(func() string {
					x := w.Get()
					if x.Name != "" {
						return x.Name
					}
					return "Workspace " + strconv.Itoa(x.N)
				}).Style(sideName, s.TextColor(func() s.Color {
					if shown.Get() {
						return theme.Text()
					}
					return theme.Text2()
				}))
				ui.Text(func() string {
					c := w.Get().Panes
					if c == 1 {
						return "1 pane"
					}
					return strconv.Itoa(c) + " panes"
				}).Style(sideCount, s.TextColor(theme.Text3))
			})
			ui.Box().Style(sideKeyCap,
				s.Background(func() s.Color {
					if shown.Get() {
						return theme.AccentSoft()
					}
					return theme.Fill()
				}),
				s.BorderColor(func() s.Color {
					if shown.Get() {
						return s.Transparent
					}
					return theme.Line()
				}),
				s.TextColor(func() s.Color {
					if shown.Get() {
						return theme.AccentText()
					}
					return theme.Text3()
				}),
			).Children(func() {
				ui.Text(strconv.Itoa(n)).Style(theme.CountBadgeText)
			})
		})
}
