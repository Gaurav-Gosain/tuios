// Package workspaces is the workspace control of the guios2 top bar: a
// pill per workspace of the shown session, with its name, its state dot
// and its minimized panes, and a button for a new workspace. A pill shows
// its workspace on a click, renames it from its menu, and takes a pane
// dropped on it.
package workspaces

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Options connect the control to commands other streams own. Each may be
// nil.
type Options struct {
	// MovePane moves a pane of a session to the workspace n.
	MovePane func(session, pane string, n int)
}

// PaneDrag is what a pane's header drags: a drop on a pill moves the pane
// to that workspace.
type PaneDrag struct {
	Session, Pane string
}

// Max is the highest workspace number.
const Max = 9

// Free returns the lowest workspace of s that holds no pane and is not
// shown, 0 when all nine are taken.
func Free(workspaces []proto.Workspace, shown int) int {
	for n := 1; n <= Max; n++ {
		if n == shown {
			continue
		}
		if !slices.ContainsFunc(workspaces, func(w proto.Workspace) bool { return w.N == n && w.Panes > 0 }) {
			return n
		}
	}
	return 0
}

// Name is the label of a workspace: its name, else its number.
func Name(w proto.Workspace) string {
	if w.Name != "" {
		return w.Name
	}
	return strconv.Itoa(w.N)
}

var (
	track    = s.Of(s.Direction(s.Horizontal), s.Height(34), s.Padding(0, 4), s.Gap(3), s.Radius(9), s.Align(s.Center), s.MinWidth(0), s.Shrink(0.25), s.Overflow(s.ScrollX), s.BorderWidth(1))
	pill     = s.Of(s.Direction(s.Horizontal), s.Height(26), s.NoShrink(true), s.MinWidth(30), s.Padding(0, 11), s.Gap(6), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
	numLabel = s.Of(s.FontSize(12.5), s.FontWeight(s.Semibold), s.SingleLine(true), s.FontFeatures("tnum"))
	label    = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true), s.MaxWidth(104), s.Ellipsis("…"), s.FontFeatures("tnum"))
	minCount = s.Of(s.FontSize(12.5), s.SingleLine(true), s.FontFeatures("tnum"))
	dot      = s.Of(s.Width(7), s.Height(7), s.Radius(3.5), s.NoShrink(true))
	add      = s.Of(s.Width(28), s.NoShrink(true), s.Height(26), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)))
	addIcon = s.Of(s.Width(14), s.Height(14))
	input   = s.Of(s.Width(96), s.Height(24), s.Padding(0, 6), s.Radius(5), s.FontSize(13), s.FontWeight(s.Medium))
)

var plusIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M5 12h14M12 5v14"/></svg>`))

// Control shows the workspaces of the shown session. Put it in the top
// bar.
func Control(st *store.Store, o Options) {
	ui.DynamicOn(st.Selected.Get, func(id string) {
		sess := st.Session(id)
		if sess == nil {
			return
		}
		control(st, sess, o)
	})
}

func control(st *store.Store, sess *store.Session, o Options) {
	nums := ui.NewMemoFunc(func() []int {
		ws := sess.Workspaces.Get()
		out := make([]int, len(ws))
		for i, w := range ws {
			out[i] = w.N
		}
		return out
	}, slices.Equal)
	free := ui.NewMemo(func() int { return Free(sess.Workspaces.Get(), sess.Workspace.Get()) })
	renaming := ui.NewSignal(0)
	ui.Row().Style(track, s.Background(theme.Well), s.BorderColor(theme.Line)).Hidden(func() bool { return len(nums.Get()) == 0 }).Children(func() {
		ui.For(nums, func(n int) int { return n }, func(n int) {
			workspacePill(st, sess, n, renaming, o)
		})
		ui.Show(func() bool { return free.Get() > 0 }, func() {
			ui.Box().Style(add, s.TextColor(theme.Text3)).Focusable().Role(ui.RoleButton).Label(locales.WorkspaceNew()).Tooltip(locales.WorkspaceNewTip()).
				OnClick(func() {
					if n := free.Peek(); n > 0 {
						st.ShowWorkspace(sess.ID, n)
					}
				}).
				OnDrop(func(d PaneDrag, _ ui.Point) {
					if d.Session == sess.ID && o.MovePane != nil {
						if n := free.Peek(); n > 0 {
							o.MovePane(sess.ID, d.Pane, n)
						}
					}
				}).
				Children(func() { ui.Icon(plusIcon).Style(addIcon) })
		})
	})
}

func workspacePill(st *store.Store, sess *store.Session, n int, renaming *ui.Signal[int], o Options) {
	w := ui.NewMemoFunc(func() proto.Workspace {
		for _, w := range sess.Workspaces.Get() {
			if w.N == n {
				return w
			}
		}
		return proto.Workspace{N: n}
	}, proto.SameWorkspace)
	shown := ui.NewMemo(func() bool { return sess.Workspace.Get() == n })
	over := ui.NewSignal(false)
	hovered := ui.NewSignal(false)
	editing := ui.NewMemo(func() bool { return renaming.Get() == n })
	win := ui.Current().Size()
	numbered := func() bool { return win.Get().Width < 820 && len(sess.Workspaces.Get()) >= 3 }
	ui.Row().Style(pill,
		s.Background(func() s.Color {
			switch {
			case over.Get():
				return theme.AccentSoft()
			case shown.Get():
				return theme.Accent()
			case hovered.Get():
				return theme.Fill()
			}
			return s.Transparent
		}),
	).Focusable().Role(ui.RoleButton).
		Label(func() string { return locales.WorkspaceTip(w.Get().Panes, Name(w.Get())) }).
		Tooltip(func() string {
			x := w.Get()
			tip := locales.WorkspaceTip(x.Panes, Name(x))
			if x.Minimized > 0 {
				tip += " · " + locales.WorkspaceMinimized(strconv.Itoa(x.Minimized))
			}
			return tip
		}).
		OnHover(hovered.Set).
		OnClick(func() {
			if !shown.Peek() && !editing.Peek() {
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
		ContextMenu(menu.Of(func(m *ui.Menu) {
			m.Item(locales.SessionRename()).OnClick(func() { renaming.Set(n) })
			if o.MovePane != nil && !shown.Peek() {
				m.Item(locales.MenuMovePaneToWorkspace()).Disabled(sess.Focus.Peek() == "").OnClick(func() {
					o.MovePane(sess.ID, sess.Focus.Peek(), n)
				})
			}
		})).
		Children(func() {
			ui.Show(editing.Get, func() { renameInput(st, sess, w.Peek(), renaming) }, func() {
				ui.Show(func() bool { return !numbered() && w.Get().Name != "" }, func() {
					ui.Text(strconv.Itoa(n)).Style(numLabel, s.TextColor(func() s.Color {
						if shown.Get() {
							return theme.AccentInk().Alpha(0.75)
						}
						return theme.Text4()
					}))
				})
				ui.Text(func() string {
					if numbered() {
						return strconv.Itoa(n)
					}
					return Name(w.Get())
				}).Style(label, s.TextColor(func() s.Color {
					if shown.Get() {
						return theme.AccentInk()
					}
					if hovered.Get() {
						return theme.Text()
					}
					return theme.Text2()
				}))
				ui.Show(func() bool { return w.Get().Minimized > 0 }, func() {
					ui.Text(func() string { return "−" + strconv.Itoa(w.Get().Minimized) }).Style(minCount, s.TextColor(func() s.Color {
						if shown.Get() {
							return theme.AccentInk().Alpha(0.75)
						}
						return theme.Text4()
					}))
				})
				ui.Show(func() bool { return dotColor(w.Get()) != "" }, func() {
					ui.Box().Style(dot, s.Background(func() s.Color {
						if shown.Get() {
							switch dotColor(w.Get()) {
							case "need":
								return s.LightDark(s.Hex("#ffd166"), s.Hex("#9a3412"))
							case "err":
								return s.LightDark(s.Hex("#fca5a5"), s.Hex("#991b1b"))
							case "ok":
								return s.LightDark(s.Hex("#86efac"), s.Hex("#166534"))
							default:
								return theme.AccentInk()
							}
						}
						switch dotColor(w.Get()) {
						case "need":
							return theme.Need()
						case "err":
							return theme.Err()
						case "ok":
							return theme.Ok()
						}
						return theme.Work()
					})).Label(func() string { return dotWord(w.Get()) })
				})
			})
		})
}

func dotColor(w proto.Workspace) string {
	switch {
	case w.Status == proto.Waiting:
		return "need"
	case w.Status == proto.Failed:
		return "err"
	case w.Unread:
		return "ok"
	case w.Status == proto.Working:
		return "work"
	}
	return ""
}

func dotWord(w proto.Workspace) string {
	switch dotColor(w) {
	case "need":
		return locales.StatusNeedsYou()
	case "err":
		return locales.StatusFailed()
	case "ok":
		return locales.StatusDone()
	case "work":
		return locales.StatusWorking()
	}
	return ""
}

func renameInput(st *store.Store, sess *store.Session, w proto.Workspace, renaming *ui.Signal[int]) {
	buf := ui.NewSignal(w.Name)
	done := false
	end := func(keep bool) {
		if done {
			return
		}
		done = true
		if keep {
			if name := strings.TrimSpace(buf.Peek()); name != w.Name {
				st.RenameWorkspace(sess.ID, w.N, name, nil)
			}
		}
		if renaming.Peek() == w.N {
			renaming.Set(0)
		}
	}
	in := ui.TextInputBase(buf).Placeholder(strconv.Itoa(w.N)).OnSubmit(func() { end(true) })
	in.Style(input, s.Background(theme.Well), s.TextColor(theme.Text)).Label(locales.SessionRename()).
		OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key == ui.KeyEscape {
				end(false)
				return true
			}
			return false
		}).
		OnFocus(func(on bool) {
			if !on {
				end(true)
			}
		}).
		AutoFocus()
	in.SetTextSelection(0, len(buf.Peek()))
}
