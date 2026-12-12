// Package shell is the window of guios2: the sidebar, the top bar and the
// stage, where the selected session's panes show in their slots.
package shell

import (
	"slices"
	"strconv"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Options change what the shell shows.
type Options struct {
	// Sidebar makes the sidebar's content. Nil shows the session list.
	Sidebar func(st *store.Store)
	// Workspaces makes the workspace control of the top bar. Nil shows a
	// plain button per workspace.
	Workspaces func(st *store.Store)
	// Empty makes the stage when no session is open and the daemon is
	// connected. Nil shows a line of text.
	Empty func()
}

// Shell is the state of the window's chrome.
type Shell struct {
	Store *store.Store
	// SidebarShown tells whether the sidebar shows.
	SidebarShown *ui.Signal[bool]
	opts         Options
}

// New returns a shell over st.
func New(st *store.Store, o Options) *Shell {
	return &Shell{Store: st, SidebarShown: ui.NewSignal(true), opts: o}
}

var (
	root     = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill))
	sidebar  = s.Of(s.Width(theme.SidebarWidth), s.Height(s.Fill), s.NoShrink(true), s.Padding(0, 8, 8, 8), s.Gap(2))
	main     = s.Of(s.Grow(1), s.Height(s.Fill))
	topBar   = s.Of(s.Direction(s.Horizontal), s.Height(theme.TopBar), s.Padding(0, 16, 0, 8), s.Gap(10), s.Align(s.Center), s.NoShrink(true))
	nameText = s.Of(s.FontSize(14), s.FontWeight(s.Semibold), s.SingleLine(true))
	metaText = s.Of(s.FontSize(13), s.SingleLine(true))
	segments = s.Of(s.Direction(s.Horizontal), s.Padding(3), s.Gap(2), s.Radius(8))
	segment  = s.Of(s.Width(28), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.FontSize(12), s.FontWeight(s.Medium))
	label    = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.Padding(16, 10, 6, 10))
	row      = s.Of(s.Direction(s.Horizontal), s.Height(34), s.Padding(0, 10), s.Gap(8), s.Align(s.Center), s.Radius(8))
	rowName  = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true), s.Shrink(1))
	rowMeta  = s.Of(s.FontSize(12), s.SingleLine(true), s.Shrink(1))
	rowCount = s.Of(s.FontSize(12), s.Grow(1), s.TextAlign(s.End))
	head     = s.Of(s.Height(theme.TopBar), s.NoShrink(true))
	banner   = s.Of(s.Padding(8, 16), s.FontSize(12))
)

// View makes the window's content. Call it as the window's view.
func (sh *Shell) View() {
	c := ui.Current()
	theme.Apply()
	c.Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
	win := c.Size()
	bar := c.TitleBar()
	stageSize := func() ui.Size {
		w := win.Get()
		if sh.SidebarShown.Get() {
			w.Width -= theme.SidebarWidth
		}
		w.Height -= theme.TopBar
		return ui.Size{Width: max(w.Width, 0), Height: max(w.Height, 0)}
	}
	ui.Shortcut(ui.Cmd, ui.KeyB, func() { sh.SidebarShown.Set(!sh.SidebarShown.Peek()) })
	ui.Row().Style(root).Children(func() {
		ui.Show(sh.SidebarShown, func() {
			ui.Column().Style(sidebar).Children(func() {
				ui.Box().Style(head, s.PaddingStart(func() float32 { return bar.Get().Left })).DragWindow()
				if sh.opts.Sidebar != nil {
					sh.opts.Sidebar(sh.Store)
				} else {
					SessionList(sh.Store)
				}
			})
		})
		ui.Column().Style(main).Children(func() {
			sh.topBar()
			ui.Show(func() bool { return sh.Store.Conn.Get().Phase != store.Connected }, func() {
				ui.Text(func() string { return connText(sh.Store.Conn.Get()) }).Style(banner, s.TextColor(theme.Text3))
			})
			stage(sh.Store, stageSize, sh.opts.Empty)
		})
	})
}

func connText(c store.Conn) string {
	switch c.Phase {
	case store.Connecting:
		return "Connecting to the tuios daemon."
	case store.Lost:
		if c.Err != "" {
			return "The tuios daemon is not available: " + c.Err
		}
		return "The connection to the tuios daemon stopped. guios tries again."
	}
	return ""
}

func (sh *Shell) topBar() {
	st := sh.Store
	cur := ui.NewMemo(func() *store.Session { return st.Session(st.Selected.Get()) })
	read := func(pick func(*store.Session) string) func() string {
		return func() string {
			if s := cur.Get(); s != nil {
				return pick(s)
			}
			return ""
		}
	}
	spaces := ui.NewMemoFunc(func() []proto.Workspace {
		if s := cur.Get(); s != nil {
			return s.Workspaces.Get()
		}
		return nil
	}, slices.Equal)
	shown := ui.NewMemo(func() int {
		if s := cur.Get(); s != nil {
			return s.Workspace.Get()
		}
		return 0
	})
	ui.Row().Style(topBar).DragWindow().Children(func() {
		ui.Text(read(func(s *store.Session) string { return s.Name.Get() })).Style(nameText, s.TextColor(theme.Text))
		ui.Text(read(func(s *store.Session) string { return s.Project.Get() })).Style(metaText, s.TextColor(theme.Text3))
		ui.Box().Style(s.Grow(1))
		if sh.opts.Workspaces != nil {
			sh.opts.Workspaces(st)
			return
		}
		ui.Row().Style(segments, s.Background(theme.Fill)).Hidden(func() bool { return len(spaces.Get()) < 2 }).Children(func() {
			ui.For(spaces, func(w proto.Workspace) int { return w.N }, func(w proto.Workspace) {
				n := w.N
				on := ui.NewMemo(func() bool { return shown.Get() == n })
				ui.Box().Style(segment,
					s.Background(func() s.Color {
						if on.Get() {
							return theme.Fill2()
						}
						return s.Transparent
					}),
					s.TextColor(func() s.Color {
						if on.Get() {
							return theme.Text()
						}
						return theme.Text3()
					}),
				).Label("Workspace " + strconv.Itoa(n)).Role(ui.RoleButton).
					OnClick(func() {
						if s := cur.Peek(); s != nil {
							st.ShowWorkspace(s.ID, n)
						}
					}).
					Children(func() { ui.Text(strconv.Itoa(n)) })
			})
		})
	})
}

// SessionList is the plain list of sessions the sidebar shows until the
// sidebar stream lands: a row per session, the selected one marked.
func SessionList(st *store.Store) {
	ui.Text("Sessions").Style(label, s.TextColor(theme.Text3))
	sel := ui.NewSelector[string](st.Selected)
	ui.For(st.Sessions, func(id string) string { return id }, func(id string) {
		sess := st.Session(id)
		if sess == nil {
			return
		}
		count := ui.NewMemo(func() int { return len(sess.Panes.Get()) })
		ui.Row().Style(row,
			s.Background(func() s.Color {
				if sel.Is(id) {
					return theme.Sel()
				}
				return s.Transparent
			}),
		).Role(ui.RoleButton).Label(sess.Name).OnClick(func() { st.Select(id) }).Children(func() {
			ui.Text(sess.Name).Style(rowName, s.TextColor(theme.Text))
			ui.Text(sess.Project).Style(rowMeta, s.TextColor(theme.Text3))
			ui.Text(func() string { return strconv.Itoa(count.Get()) }).Style(rowCount, s.TextColor(theme.Text4))
		})
	})
}
