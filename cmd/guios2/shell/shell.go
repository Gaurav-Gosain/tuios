// Package shell is the window of guios2: the sidebar, the top bar and the
// stage, where the selected session's panes show in their slots.
package shell

import (
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/commands"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Options change what the shell shows.
type Options struct {
	LineHeight func() float32
	// CellWidth is the width of a terminal cell. Nil sends the daemon no pane
	// area, so it lays panes out in a box of its own.
	CellWidth func() float32
	// Sidebar makes the sidebar's content. Nil shows the session list.
	Sidebar func(st *store.Store)
	// Workspaces makes the workspace control of the top bar. Nil shows a
	// plain button per workspace.
	Workspaces func(st *store.Store)
	// Empty makes the stage when no session is open and the daemon is
	// connected. Nil shows a line of text.
	Empty func()
	// ModeActive, when returning true, replaces the pane stage with ModeView
	// and uses ModeTopBar (if non-nil) for the top bar.
	ModeActive func() bool
	ModeView   func()
	ModeTopBar func()
	// StageActions adds quick split, equalize and new-pane actions in the
	// right side of the top bar when a session is selected.
	StageActions bool
	// Glance shows the end of a pane of a machine, live and read-only, in the
	// room size gives. CursorLine is the row of a pane's cursor and how many
	// cells of it hold text, and Unwatch ends its tracking. Without Glance
	// there is no picture in picture.
	Glance     func(host, id string, size func() ui.Size)
	CursorLine func(id string) (row, width int, ok bool)
	Unwatch    func()
	// PiP is the [pip] section of config.toml. Nil stands for the defaults.
	PiP func() config.PiPConfig
	// Scratch is the scratch terminal of a name: the title and the size of its
	// box. ScratchAway tells that a window of its own shows the scratch
	// terminal, so the stage does not.
	Scratch     func(name string) store.Scratch
	ScratchAway func() bool
	// LabelsActive, when non-nil and returning true, draws numbered pane badges
	// (1..9, 0) over every visible pane on the stage.
	LabelsActive func() bool
	// PaneMenu builds the menu of a right-click on a pane's header. Nil
	// shows none.
	PaneMenu PaneMenu
	// ShowTrafficLights renders the three macOS window buttons in the top-left
	// of the sidebar for headless macOS previews. Native macOS windows draw
	// their own controls and leave this false.
	ShowTrafficLights bool
	// RetryConnect wakes an immediate daemon reconnect attempt when the user
	// clicks Try again on the disconnected card.
	RetryConnect func()
}

// PaneMenu adds the rows of the menu of a pane to m.
type PaneMenu func(m *ui.Menu, session, pane string)

// Shell is the state of the window's chrome.
type Shell struct {
	Store *store.Store
	// SidebarShown tells whether the sidebar shows.
	SidebarShown *ui.Signal[bool]
	opts         Options
	pip          *pip
	stage        *stageView
}

// ShownPane is a pane on the stage: its box in the window and its layer. A pane
// with a higher layer is over one with a lower layer.
type ShownPane struct {
	ID    string
	Box   ui.Rect
	Layer int
}

// Shown returns the panes that the stage shows and the part of the window they
// show in. With the scratch terminal open, these are its panes.
func (sh *Shell) Shown() ([]ShownPane, ui.Rect) {
	v := sh.stage
	if v == nil {
		return nil, ui.Rect{}
	}
	if v.box != nil && v.box.strip != nil {
		v = v.box
	}
	t := v.strip
	if t == nil {
		return nil, ui.Rect{}
	}
	var out []ShownPane
	r := t.res.Peek()
	for i, id := range r.Order {
		el := t.frames[id]
		if !el.Valid() {
			continue
		}
		layer := i + 1
		if i >= len(r.Order)-r.Floats {
			layer += floatLayer
		}
		out = append(out, ShownPane{ID: id, Box: el.Bounds(), Layer: layer})
	}
	return out, t.stage.Bounds()
}

// New returns a shell over st.
func New(st *store.Store, o Options) *Shell {
	sh := &Shell{Store: st, SidebarShown: ui.NewSignal(true), opts: o}
	sh.pip = newPiP(st, &sh.opts)
	return sh
}

var (
	root        = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill))
	sidebarWrap = s.Of(s.Height(s.Fill), s.NoShrink(true), s.Overflow(s.Clip))
	sidebar     = s.Of(s.Height(s.Fill), s.NoShrink(true), s.Padding(0, 12, 10, 12), s.Gap(2), s.BorderWidth(0, 1, 0, 0))
	main        = s.Of(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Overflow(s.Clip))
	modeLayer   = s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill))
	topBar      = s.Of(s.Direction(s.Horizontal), s.Height(theme.TopBar), s.Padding(0, 16, 0, 16), s.Gap(12), s.Align(s.Center), s.NoShrink(true))
	nameText    = s.Of(s.FontSize(15.5), s.FontWeight(s.Semibold), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Ellipsis("…"))
	metaText    = s.Of(s.FontSize(13.5), s.SingleLine(true), s.MinWidth(0), s.Shrink(2), s.Ellipsis("…"))
	branchBox   = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.Shrink(2), s.Overflow(s.Clip))
	branchIc    = s.Of(s.Width(14), s.Height(14), s.NoShrink(true))
	segments    = s.Of(s.Direction(s.Horizontal), s.Padding(3), s.Gap(2), s.Radius(9))
	segment     = s.Of(s.Width(30), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.FontSize(13), s.FontWeight(s.Medium))
	label       = s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.Padding(16, 10, 6, 10))
	row         = s.Of(s.Direction(s.Horizontal), s.Height(36), s.Padding(0, 10), s.Gap(8), s.Align(s.Center), s.Radius(8))
	rowName     = s.Of(s.FontSize(13.5), s.FontWeight(s.Medium), s.SingleLine(true), s.Shrink(1))
	rowMeta     = s.Of(s.FontSize(12.5), s.SingleLine(true), s.Shrink(1))
	rowCount    = s.Of(s.FontSize(12.5), s.Grow(1), s.TextAlign(s.End))
	head        = s.Of(s.Direction(s.Horizontal), s.Height(theme.TopBar), s.Align(s.Center), s.NoShrink(true))
	lightsRow   = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.PaddingStart(8), s.Align(s.Center), s.NoShrink(true))
	lightDot    = s.Of(s.Width(12), s.Height(12), s.Radius(6), s.NoShrink(true))
	topBtn      = s.Of(s.Direction(s.Horizontal), s.Height(28), s.Padding(0, 8), s.Gap(5), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer),
		s.FontSize(12), s.FontWeight(s.Medium),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)))
	topBtnIc = s.Of(s.Width(15), s.Height(15), s.NoShrink(true))
	connWrap = s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24))
	connCard = s.Of(s.MaxWidth(440), s.Width(s.Fill), s.Padding(28, 30), s.Gap(12), s.Align(s.Center), s.Radius(14), s.BorderWidth(1))
	connErr  = s.Of(s.Width(s.Fill), s.Padding(10, 12), s.Radius(8), s.BorderWidth(1), s.FontSize(12), s.LineHeight(1.45), s.MaxLines(4))
	connBtn  = s.Of(s.Height(34), s.Padding(0, 16), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.FontSize(13), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer))
)

var (
	sidebarToggleIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M9 3v18"/></svg>`))
	branchIcon        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><line x1="6" x2="6" y1="3" y2="15"/><circle cx="18" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M18 9a9 9 0 0 1-9 9"/></svg>`))
	splitActionIcon   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M12 3v18"/></svg>`))
	splitDownIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M3 12h18"/></svg>`))
	gridActionIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect width="7" height="7" x="3" y="3" rx="1"/><rect width="7" height="7" x="14" y="3" rx="1"/><rect width="7" height="7" x="14" y="14" rx="1"/><rect width="7" height="7" x="3" y="14" rx="1"/></svg>`))
)

func (o *Options) cells(size func() ui.Size) func() [2]int {
	return func() [2]int {
		sz, w, h := size(), max(o.CellWidth(), 1), max(o.LineHeight(), 1)
		return [2]int{int((sz.Width - 2*theme.PaneOuter + theme.PaneGap) / w), int((sz.Height - theme.PaneOuter + theme.PaneGap) / h)}
	}
}

// View makes the window's content. Call it as the window's view.
func (sh *Shell) View() {
	c := ui.Current()
	theme.Apply()
	c.Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
	win := c.Size()
	bar := c.TitleBar()
	sidebarVisible := func() bool {
		if win.Get().Width < 640 && sh.opts.ModeActive != nil && sh.opts.ModeView != nil && sh.opts.ModeActive() {
			return false
		}
		return sh.SidebarShown.Get()
	}
	sbW := func() float32 { return theme.SidebarWidthFor(win.Get().Width) }
	stageSize := func() ui.Size {
		w := win.Get()
		if sidebarVisible() {
			w.Width -= sbW()
		}
		w.Height -= theme.TopBar
		return ui.Size{Width: max(w.Width, 0), Height: max(w.Height, 0)}
	}
	var grid func() [2]int
	if sh.opts.CellWidth != nil && sh.opts.LineHeight != nil {
		var last func()
		grid = sh.opts.cells(stageSize)
		ui.Watch(grid, func(g, prev [2]int) {
			if last != nil {
				last()
			}
			last = nil
			if prev == [2]int{} {
				sh.Store.SetGrid(g[0], g[1])
				return
			}
			last = c.After(80*time.Millisecond, func() { sh.Store.SetGrid(g[0], g[1]) })
		})
	}
	sh.stage = &stageView{size: stageSize, labels: sh.opts.LabelsActive, lineHeight: sh.opts.LineHeight, grid: grid, paneMenu: sh.opts.PaneMenu, pip: sh.pip, opts: &sh.opts}
	ui.Shortcut(ui.Cmd, ui.KeyB, func() { sh.SidebarShown.Set(!sh.SidebarShown.Peek()) })
	ui.Row().Style(root).Children(func() {
		ui.Box().Style(sidebarWrap,
			theme.MotionSidebarStyle(),
			s.Width(func() float32 {
				if sidebarVisible() {
					return sbW()
				}
				return 0
			}),
			s.Opacity(func() float32 {
				if sidebarVisible() {
					return 1
				}
				return 0
			}),
		).Children(func() {
			ui.Show(sidebarVisible, func() {
				ui.Column().Style(sidebar, s.Width(sbW), theme.MotionSidebarInnerStyle(), s.Background(theme.SidebarBg), s.BorderColor(theme.Line)).Children(func() {
					ui.Row().Style(head, s.PaddingStart(func() float32 {
						if sh.opts.ShowTrafficLights {
							return 0
						}
						return bar.Get().Left
					})).DragWindow().Children(func() {
						if sh.opts.ShowTrafficLights {
							ui.Row().Style(lightsRow).Children(func() {
								ui.Box().Style(lightDot, s.Background(s.Hex("#ee615e")))
								ui.Box().Style(lightDot, s.Background(s.Hex("#edb23c")))
								ui.Box().Style(lightDot, s.Background(s.Hex("#31c154")))
							})
						}
						ui.Box().Style(s.Grow(1))
						ui.Box().Style(topBtn, s.TextColor(theme.Text3)).Focusable().Role(ui.RoleButton).Label("Hide sidebar").
							OnClick(func() { sh.SidebarShown.Set(false) }).
							Children(func() { ui.Icon(sidebarToggleIcon).Style(topBtnIc) })
					})
					if sh.opts.Sidebar != nil {
						sh.opts.Sidebar(sh.Store)
					} else {
						SessionList(sh.Store)
					}
				})
			})
		})
		ui.Column().Style(main).Children(func() {
			if sh.opts.ModeActive != nil && sh.opts.ModeView != nil {
				showPage := func() bool {
					return sh.Store.Conn.Get().Phase == store.Connected && sh.opts.ModeActive()
				}
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Hidden(showPage).Children(func() {
					sh.topBar()
					ui.Show(func() bool { return sh.Store.Conn.Get().Phase != store.Connected }, func() {
						connView(sh.Store.Conn.Get, sh.opts.RetryConnect)
					}, func() {
						sh.stage.stage(sh.Store)
					})
				})
				ui.Show(showPage, func() {
					ui.Column().Style(modeLayer, theme.MotionPageStyle(), s.Background(theme.Base)).Children(func() {
						if sh.opts.ModeTopBar != nil {
							ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.PaddingStart(func() float32 {
								if sidebarVisible() {
									return 0
								}
								return bar.Get().Left
							})).Children(sh.opts.ModeTopBar)
						} else {
							sh.topBar()
						}
						sh.opts.ModeView()
					})
				})
			} else {
				sh.topBar()
				ui.Show(func() bool { return sh.Store.Conn.Get().Phase != store.Connected }, func() {
					connView(sh.Store.Conn.Get, sh.opts.RetryConnect)
				}, func() {
					sh.stage.stage(sh.Store)
				})
			}
		})
	})
}

func connView(conn func() store.Conn, retry func()) {
	win := ui.Current().Size()
	compact := func() bool { return win.Get().Height < 500 }
	pad := s.Dynamic(func() s.Attr {
		if compact() {
			return s.Of(s.Padding(10), s.Gap(7))
		}
		return s.Attr{}
	})
	ui.Column().Style(connWrap, pad).Children(func() {
		ui.Column().Style(connCard, pad, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
			ui.DynamicOn(func() store.Phase { return conn().Phase }, func(phase store.Phase) {
				if phase == store.Connecting {
					ui.Spinner()
					ui.Text("Connecting to this computer.").Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(theme.Text))
					ui.Text("Your sessions appear when guios connects.").Style(s.FontSize(12.5), s.TextColor(theme.Text3), s.TextAlign(s.Center))
					return
				}
				ui.Text("Cannot connect to this computer.").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.TextAlign(s.Center))
				ui.Text("Choose Try again to reconnect.").Style(s.FontSize(13), s.TextColor(theme.Text2), s.TextAlign(s.Center))
				ui.Show(func() bool { return cleanConnErr(conn().Err) != "" }, func() {
					ui.Box().Style(connErr, s.Background(theme.Well), s.BorderColor(theme.Line)).Children(func() {
						ui.Text(func() string { return cleanConnErr(conn().Err) }).Style(s.FontSize(12), s.TextColor(theme.Text3), s.MaxLines(3), s.Ellipsis("…"))
					})
				})
				if retry != nil {
					ui.ButtonBase().Style(connBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk), s.MarginTop(4)).
						Label("Try again").OnClick(retry).
						Children(func() { ui.Text("Try again") })
				}
			})
		})
	})
}

func cleanConnErr(msg string) string {
	for {
		trimmed := msg
		for _, prefix := range []string{
			"could not start the tuios daemon: ",
			"the tuios daemon did not start: ",
		} {
			if len(trimmed) > len(prefix) && trimmed[:len(prefix)] == prefix {
				trimmed = trimmed[len(prefix):]
			}
		}
		if trimmed == msg {
			break
		}
		msg = trimmed
	}
	for len(msg) > 0 && (msg[len(msg)-1] == ' ' || msg[len(msg)-1] == ':') {
		msg = msg[:len(msg)-1]
	}
	return msg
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
	}, proto.SameWorkspaces)
	shown := ui.NewMemo(func() int {
		if s := cur.Get(); s != nil {
			return s.Workspace.Get()
		}
		return 0
	})
	branch := ui.NewMemo(func() string {
		sess := cur.Get()
		if sess == nil {
			return ""
		}
		d := sess.Data.Get()
		if d.Git != nil && d.Git.Branch != "" {
			return d.Git.Branch
		}
		if d.Checkout != nil && d.Checkout.Branch != "" {
			return d.Checkout.Branch
		}
		return ""
	})
	bar := ui.Current().TitleBar()
	ui.Row().Style(topBar,
		s.PaddingStart(func() float32 {
			if !sh.SidebarShown.Get() {
				return bar.Get().Left + 14
			}
			return 14
		}),
		s.PaddingEnd(func() float32 { return bar.Get().Right + 14 }),
	).DragWindow().Children(func() {
		ui.Show(func() bool { return !sh.SidebarShown.Get() }, func() {
			ui.Box().Style(topBtn, s.TextColor(theme.Text3)).Focusable().Role(ui.RoleButton).Label("Show sidebar").
				OnClick(func() { sh.SidebarShown.Set(true) }).
				Children(func() { ui.Icon(sidebarToggleIcon).Style(topBtnIc) })
		})
		ui.Text(func() string {
			if s := cur.Get(); s != nil {
				return s.Caption()
			}
			return "guios"
		}).Style(nameText, s.TextColor(theme.Text))
		ui.Show(func() bool { return branch.Get() != "" }, func() {
			ui.Row().Style(branchBox).Children(func() {
				ui.Icon(branchIcon).Style(branchIc, s.TextColor(theme.Text3))
				ui.Text(branch.Get).Style(metaText, s.TextColor(theme.Text3))
			})
		}, func() {
			ui.Text(read(func(s *store.Session) string {
				if pr := s.Project.Get(); pr != "" && pr != "sessions" && !strings.EqualFold(pr, s.Name.Get()) {
					return pr
				}
				return ""
			})).Style(metaText, s.TextColor(theme.Text3))
		})
		ui.Box().Style(s.Grow(1))
		if sh.opts.Workspaces != nil {
			sh.opts.Workspaces(st)
		} else {
			ui.Row().Style(segments, s.Background(theme.Fill)).Hidden(func() bool { return len(spaces.Get()) < 2 }).Children(func() {
				ui.For(spaces, func(w proto.Workspace) int { return w.N }, func(w proto.Workspace) {
					n := w.N
					on := ui.NewMemo(func() bool { return shown.Get() == n })
					ui.Box().Style(segment,
						s.Background(func() s.Color {
							if on.Get() {
								return theme.Accent()
							}
							return s.Transparent
						}),
						s.TextColor(func() s.Color {
							if on.Get() {
								return theme.AccentInk()
							}
							return theme.Text3()
						}),
					).Focusable().Label("Workspace " + strconv.Itoa(n)).Role(ui.RoleButton).
						OnClick(func() {
							if s := cur.Peek(); s != nil {
								st.ShowWorkspace(s.ID, n)
							}
						}).
						Children(func() { ui.Text(strconv.Itoa(n)) })
				})
			})
		}
		if sh.opts.StageActions {
			ui.Box().Style(s.Grow(1))
			win := ui.Current().Size()
			compactActions := func() bool { return win.Get().Width > 0 && win.Get().Width < 760 }
			ui.Show(func() bool { return cur.Get() != nil }, func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.ButtonBase().Style(topBtn, s.TextColor(theme.Text2)).KeepFocus().Label(commands.Name("split_vertical")).Tooltip(commands.Name("split_vertical")).
						OnClick(func() {
							if s := cur.Peek(); s != nil {
								st.Split(s.ID, s.Focus.Peek(), "right")
							}
						}).
						Children(func() {
							ui.Icon(splitActionIcon).Style(topBtnIc)
							ui.Text(commands.Name("split_vertical")).Style(s.SingleLine(true)).Hidden(compactActions)
						})
					ui.ButtonBase().Style(topBtn, s.TextColor(theme.Text2)).KeepFocus().Label(commands.Name("split_horizontal")).Tooltip(commands.Name("split_horizontal")).
						OnClick(func() {
							if s := cur.Peek(); s != nil {
								st.Split(s.ID, s.Focus.Peek(), "down")
							}
						}).
						Children(func() {
							ui.Icon(splitDownIcon).Style(topBtnIc)
							ui.Text(commands.Name("split_horizontal")).Style(s.SingleLine(true)).Hidden(compactActions)
						})
					ui.ButtonBase().Style(topBtn, s.TextColor(theme.Text2)).Label(commands.Name("equalize_splits")).Tooltip(commands.Name("equalize_splits")).
						OnClick(func() {
							if s := cur.Peek(); s != nil {
								st.Arrange(proto.ArrangeParams{Session: s.ID, Op: "equalize"})
							}
						}).
						Children(func() {
							ui.Icon(gridActionIcon).Style(topBtnIc)
							ui.Text("Equalize").Style(s.SingleLine(true)).Hidden(func() bool { return win.Get().Width > 0 && win.Get().Width < 960 })
						})
				})
			})
		}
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
		).Focusable().Role(ui.RoleButton).Label(sess.Name).OnClick(func() { st.Select(id) }).Children(func() {
			ui.Text(sess.Name).Style(rowName, s.TextColor(theme.Text))
			ui.Text(sess.Project).Style(rowMeta, s.TextColor(theme.Text3))
			ui.Text(func() string { return strconv.Itoa(count.Get()) }).Style(rowCount, s.TextColor(theme.Text4))
		})
	})
}
