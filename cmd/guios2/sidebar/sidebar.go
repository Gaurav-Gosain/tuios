// Package sidebar is the left column of guios2: search, the Agents and
// Files entries, the sessions with a layout glyph each, the panes of the
// shown session, and the machine and settings at the foot.
//
// The session list is a ui.List keyed by session id: it makes only the
// rows in view, and a change to one session repaints or rebinds that row
// alone. Every row reads the store's signals and calls its commands.
package sidebar

import (
	"os"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/hosts"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/transfers"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Options connect the sidebar to the parts of the app other streams own.
// Each may be nil: its entry then does nothing, or does the plain thing
// the store can do alone.
type Options struct {
	// Search opens the command palette.
	Search func()
	// Inbox opens the Inbox (Agents filtered to Needs you); InboxCount
	// overrides the needs-you badge count when non-nil (for example to
	// include agents on remote machines).
	Inbox      func()
	InboxOpen  ui.Reader[bool]
	InboxCount ui.Reader[int]
	// Agents opens the agents view; AgentsOpen marks the Agents row active and
	// AgentCount reports how many agents exist across local and linked hosts.
	Agents     func()
	AgentsOpen ui.Reader[bool]
	AgentCount ui.Reader[int]
	// Files opens the files panel, and FilesOpen tells whether it shows.
	Files     func()
	FilesOpen ui.Reader[bool]
	// Review opens the changes review view; ReviewCount shows its badge.
	Review      func()
	ReviewOpen  ui.Reader[bool]
	ReviewCount ui.Reader[int]
	// Preview opens the dev server preview view when non-nil.
	Preview     func()
	PreviewOpen ui.Reader[bool]
	// ShowWorkspaceMaps enables Folio workspace layout maps under Sessions.
	ShowWorkspaceMaps bool
	// Metrics supplies CPU and memory curves shown above the sidebar footer.
	Metrics ui.Reader[MetricsSample]
	// NewSession starts a session. Nil starts one with the store, after
	// the shown session.
	NewSession func()
	// Settings opens the settings on a page ("" for the first, "hosts"
	// for the machines).
	Settings func(page string)
	// Key returns the key of a tuios action as the user binds it, for a
	// hint, "" for none.
	Key func(action string) string
	// Machine is the name of this machine. Empty reads the host name.
	Machine string
	// Sections is appearance.sidebar.sections, the order of the sections.
	// Nil stacks agents, files, sessions.
	Sections ui.Reader[string]
	// Custom is the custom section's command, which shows when Sections
	// names it.
	Custom ui.Reader[config.SidebarCustomConfig]
	// AgentList is every agent of every session, for the subagent rows
	// under an agent's pane.
	AgentList ui.Reader[[]client.Agent]
	// SubagentView is how subagent rows show. Nil takes the defaults.
	SubagentView func() config.SidebarSubagentView
	// PaneMenu adds the rows of the menu of a pane to m.
	PaneMenu func(m *ui.Menu, session, pane string)
	// Run runs an entry of the command table on the shown session.
	Run func(id string)
	// Notify shows a short message.
	Notify func(text string)
	// Dock is the dock section of the settings. Its custom components
	// show as cells above the footer. Nil or an empty section shows none.
	Dock func() config.DockConfig
	// Hosts are the linked machines. They show under the sessions, and
	// the footer counts them. Nil shows this machine only.
	Hosts *hosts.Model
	// OnCopyFile runs when a file is dropped onto a linked machine row.
	OnCopyFile func(fromHost, srcPath, toHost string)
	// OnSelectHost runs when a linked machine row is clicked.
	OnSelectHost func(host string)
	// Transfers are the copies between machines. The newest show above
	// the dock cells. Nil shows none.
	Transfers *transfers.Model
	// Ended lists ended and archived conversations returned by the daemon.
	Ended ui.Reader[[]proto.Conversation]
	// OnResumeEnded resumes an ended conversation as a live session.
	OnResumeEnded func(proto.Conversation)
	// OnArchiveEnded marks an ended conversation archived or unarchived.
	OnArchiveEnded func(proto.Conversation, bool)
	// AgentState resolves an agent pane's canonical label and status from the
	// shared agent state source so sidebar, list, and board always agree.
	AgentState func(paneID string) (label string, status proto.Status, ok bool)
}

// Sidebar is the sidebar's state.
type Sidebar struct {
	st           *store.Store
	o            Options
	renaming     *ui.Signal[string]
	closing      *ui.Signal[string]
	showArchived *ui.Signal[bool]
	subOpen      map[string]*ui.Signal[bool]
}

// New returns a sidebar over st.
func New(st *store.Store, o Options) *Sidebar {
	if o.Machine == "" {
		o.Machine = shortHost()
	}
	return &Sidebar{st: st, o: o, renaming: ui.NewSignal(""), closing: ui.NewSignal(""), showArchived: ui.NewSignal(false), subOpen: map[string]*ui.Signal[bool]{}}
}

func shortHost() string {
	name, _ := os.Hostname()
	if i := strings.IndexByte(name, '.'); i > 0 {
		name = name[:i]
	}
	return name
}

var (
	column    = s.Of(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	search    = s.Of(s.Direction(s.Horizontal), s.Height(35), s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.Radius(9), s.BorderWidth(1), s.NoShrink(true), s.Margin(2, 0, 12, 0))
	searchTxt = s.Of(s.FontSize(13.5), s.Grow(1), s.SingleLine(true))
	keyHint   = s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.SingleLine(true), s.NoShrink(true))
	nav       = s.Of(s.Direction(s.Horizontal), s.Height(36), s.Padding(0, 12), s.Gap(11), s.Align(s.Center), s.Radius(9), s.NoShrink(true))
	navIcon   = s.Of(s.Width(17), s.Height(17), s.NoShrink(true))
	navText   = s.Of(s.FontSize(14), s.FontWeight(s.Medium), s.Grow(1), s.SingleLine(true))
	section   = s.Of(s.Direction(s.Horizontal), s.Height(26), s.Padding(0, 4, 0, 10), s.Margin(14, 0, 4, 0), s.Align(s.Center), s.NoShrink(true))
	secText   = s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.Grow(1), s.SingleLine(true))
	iconBtn   = s.Of(s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)))
	btnIcon  = s.Of(s.Width(15), s.Height(15))
	foot     = s.Of(s.Direction(s.Horizontal), s.Height(42), s.Padding(4, 0, 0, 0), s.Gap(2), s.Align(s.Center), s.NoShrink(true))
	hairline = s.Of(s.Height(1), s.Margin(0, -12), s.NoShrink(true))
	machine  = s.Of(s.Direction(s.Horizontal), s.Height(34), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.Radius(8), s.Shrink(1), s.MinWidth(0),
		s.Hover(s.Background(s.Palette.SurfacePressed)))
	dot      = s.Of(s.Width(7), s.Height(7), s.Radius(3.5), s.NoShrink(true))
	machMore = s.Of(s.FontSize(13), s.SingleLine(true), s.NoShrink(true))
	machName = s.Of(s.FontSize(13.5), s.FontWeight(s.Medium), s.SingleLine(true), s.Shrink(1))
	chevron  = s.Of(s.Width(13), s.Height(13), s.NoShrink(true))
	hover    = s.Of(s.Hover(s.Background(s.Palette.SurfacePressed)), s.Pressed(s.Scale(0.985)), s.Focused(s.BorderColor(s.Palette.Accent)))
)

// View makes the sidebar's content in the current parent. Pass it as
// shell.Options.Sidebar.
func (sb *Sidebar) View(*store.Store) {
	ui.Column().Style(column).Children(func() {
		sb.searchRow()
		win := ui.Current().Size()
		ui.Show(func() bool { return win.Get().Height < 720 }, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MinHeight(590), s.NoShrink(true)).Children(func() {
					sb.sections()
					sb.metricsSection()
				})
			})
		}, func() {
			sb.sections()
			sb.metricsSection()
		})
		ui.Box().Style(hairline, s.Background(theme.Line))
		if sb.o.Transfers != nil {
			transfers.Section(sb.o.Transfers)
		}
		sb.dockCells()
		sb.footer()
	})
	sb.closeDialog()
}

func (sb *Sidebar) searchRow() {
	ui.Row().Style(search, s.Background(theme.Raised), s.BorderColor(theme.Line), hover, s.Cursor(s.CursorPointer)).
		Focusable().Role(ui.RoleButton).Label(locales.CommonSearch()).
		OnClick(func() { call(sb.o.Search) }).
		Children(func() {
			ui.Icon(searchIcon).Style(navIcon, s.Width(15), s.Height(15), s.TextColor(theme.Text3))
			ui.Text(locales.CommonSearch()).Style(searchTxt, s.TextColor(theme.Text3))
			if k := sb.key("palette.open"); k != "" {
				ui.Text(k).Style(keyHint, s.TextColor(theme.Text3))
			}
		})
}

func (sb *Sidebar) inboxRow() {
	open := sb.o.InboxOpen
	needs := ui.NewMemo(func() int {
		if sb.o.InboxCount != nil {
			return sb.o.InboxCount.Get()
		}
		return needCount(sb.st)
	})
	shown := func() bool {
		return needs.Get() > 0 || (open != nil && open.Get())
	}
	ui.Row().Style(nav, theme.MotionRevealStyle(), hover, s.Cursor(s.CursorPointer), s.Background(func() s.Color {
		if open != nil && open.Get() {
			return theme.NavActive()
		}
		return s.Transparent
	})).Hidden(func() bool { return !shown() }).Focusable().Role(ui.RoleButton).Label("Inbox").
		OnClick(func() {
			if sb.o.Inbox != nil {
				sb.o.Inbox()
				return
			}
			call(sb.o.Agents)
		}).
		Children(func() {
			ui.Icon(inboxIcon).Style(navIcon, s.TextColor(func() s.Color {
				if open != nil && open.Get() {
					return theme.AccentText()
				}
				return theme.Text2()
			}))
			ui.Text("Inbox").Style(navText, s.TextColor(func() s.Color {
				if open != nil && open.Get() {
					return theme.AccentText()
				}
				return theme.Text()
			}))
			ui.Show(func() bool { return needs.Get() > 0 }, func() {
				theme.CountBadge(func() string { return strconv.Itoa(needs.Get()) }, theme.NeedSoft, theme.Need)
			})
		})
}

func (sb *Sidebar) agentsRow() {
	open := sb.o.AgentsOpen
	hasAgents := ui.NewMemo(func() bool {
		if sb.o.AgentCount != nil && sb.o.AgentCount.Get() > 0 {
			return true
		}
		return agentCount(sb.st) > 0
	})
	shown := func() bool {
		return hasAgents.Get() || (open != nil && open.Get())
	}
	ui.Row().Style(nav, theme.MotionRevealStyle(), hover, s.Cursor(s.CursorPointer), s.Background(func() s.Color {
		if open != nil && open.Get() {
			return theme.NavActive()
		}
		return s.Transparent
	})).Hidden(func() bool { return !shown() }).Focusable().Role(ui.RoleButton).Label(locales.CockpitTitle()).
		OnClick(func() { call(sb.o.Agents) }).
		Children(func() {
			ui.Icon(agentsIcon).Style(navIcon, s.TextColor(func() s.Color {
				if open != nil && open.Get() {
					return theme.AccentText()
				}
				return theme.Text2()
			}))
			ui.Text(locales.CockpitTitle()).Style(navText, s.TextColor(func() s.Color {
				if open != nil && open.Get() {
					return theme.AccentText()
				}
				return theme.Text()
			}))
		})
}

func (sb *Sidebar) reviewRow() {
	open := sb.o.ReviewOpen
	count := sb.o.ReviewCount
	changes := ui.NewMemo(func() int {
		if count != nil {
			if n := count.Get(); n > 0 {
				return n
			}
		}
		return gitChangeCount(sb.st)
	})
	shown := func() bool {
		return changes.Get() > 0 || (open != nil && open.Get())
	}
	ui.Row().Style(nav, theme.MotionRevealStyle(), hover, s.Cursor(s.CursorPointer), s.Background(func() s.Color {
		if open != nil && open.Get() {
			return theme.NavActive()
		}
		return s.Transparent
	})).Hidden(func() bool { return !shown() }).Focusable().Role(ui.RoleButton).Label("Review").
		OnClick(func() { call(sb.o.Review) }).
		Children(func() {
			ui.Icon(reviewIcon).Style(navIcon, s.TextColor(func() s.Color {
				if open != nil && open.Get() {
					return theme.AccentText()
				}
				return theme.Text2()
			}))
			ui.Text("Review").Style(navText, s.TextColor(func() s.Color {
				if open != nil && open.Get() {
					return theme.AccentText()
				}
				return theme.Text()
			}))
			ui.Show(func() bool { return changes.Get() > 0 }, func() {
				theme.CountBadge(func() string { return strconv.Itoa(changes.Get()) }, theme.Fill2, theme.Text2)
			})
		})
}

func (sb *Sidebar) previewRow() {
	if sb.o.Preview == nil {
		return
	}
	open := sb.o.PreviewOpen
	ui.Row().Style(nav, hover, s.Cursor(s.CursorPointer), s.Background(func() s.Color {
		if open != nil && open.Get() {
			return theme.NavActive()
		}
		return s.Transparent
	})).Focusable().Role(ui.RoleButton).Label("Preview").
		OnClick(func() { call(sb.o.Preview) }).
		Children(func() {
			ui.Icon(previewIcon).Style(navIcon, s.TextColor(func() s.Color {
				if open != nil && open.Get() {
					return theme.AccentText()
				}
				return theme.Text2()
			}))
			ui.Text("Preview").Style(navText, s.TextColor(func() s.Color {
				if open != nil && open.Get() {
					return theme.AccentText()
				}
				return theme.Text()
			}))
		})
}

func (sb *Sidebar) filesRow() {
	open := sb.o.FilesOpen
	ui.Row().Style(nav, hover, s.Cursor(s.CursorPointer), s.Background(func() s.Color {
		if open != nil && open.Get() {
			return theme.NavActive()
		}
		return s.Transparent
	})).Focusable().Role(ui.RoleButton).Label(locales.SideFiles()).
		OnClick(func() { call(sb.o.Files) }).
		Children(func() {
			ui.Icon(folderIcon).Style(navIcon, s.TextColor(func() s.Color {
				if open != nil && open.Get() {
					return theme.AccentText()
				}
				return theme.Text2()
			}))
			ui.Text(locales.SideFiles()).Style(navText, s.TextColor(func() s.Color {
				if open != nil && open.Get() {
					return theme.AccentText()
				}
				return theme.Text()
			}))
		})
}

func needCount(st *store.Store) int {
	n := 0
	for _, id := range st.Sessions.Get() {
		sess := st.Session(id)
		if sess == nil {
			continue
		}
		for _, pid := range sess.Panes.Get() {
			if p := st.Pane(pid); p != nil && p.Status.Get() == proto.Waiting {
				n++
			}
		}
	}
	return n
}

func agentCount(st *store.Store) int {
	n := 0
	for _, id := range st.Sessions.Get() {
		sess := st.Session(id)
		if sess == nil {
			continue
		}
		for _, pid := range sess.Panes.Get() {
			if p := st.Pane(pid); p != nil && p.Agent.Get() != "" {
				n++
			}
		}
	}
	return n
}

func gitChangeCount(st *store.Store) int {
	n := 0
	for _, id := range st.Sessions.Get() {
		sess := st.Session(id)
		if sess == nil {
			continue
		}
		sd := sess.Data.Get()
		if sd.Git != nil && sd.Git.Files > 0 {
			n += sd.Git.Files
		} else if sd.Turn != nil {
			n++
		}
		for _, pid := range sess.Panes.Get() {
			p := st.Pane(pid)
			if p == nil {
				continue
			}
			pd := p.Data.Get()
			if pd.Git != nil && pd.Git.Files > 0 && (sd.Git == nil || pd.Git.Root != sd.Git.Root) {
				n += pd.Git.Files
			} else if pd.Turn != nil && sd.Turn == nil {
				n++
			}
		}
	}
	return n
}

func (sb *Sidebar) sessionsHeader() {
	ui.Row().Style(section).Children(func() {
		ui.Text(locales.PaletteSessions()).Style(secText, s.TextColor(theme.Text3))
		tip := locales.ActionNewSession()
		if k := sb.key("session.new"); k != "" {
			tip += " (" + k + ")"
		}
		ui.Box().Style(iconBtn, s.TextColor(theme.Text3)).Focusable().Role(ui.RoleButton).Label(locales.ActionNewSession()).Tooltip(tip).
			OnClick(sb.newSession).
			Children(func() { ui.Icon(plusIcon).Style(btnIcon) })
	})
}

func (sb *Sidebar) newSession() {
	if sb.o.NewSession != nil {
		sb.o.NewSession()
		return
	}
	sb.st.NewSession(sb.st.Selected.Peek())
}

func (sb *Sidebar) footer() {
	conn := sb.st.Conn
	ui.Row().Style(foot).DragWindow().Children(func() {
		ui.Row().Style(machine, s.Cursor(s.CursorPointer)).Focusable().Role(ui.RoleButton).Label(sb.o.Machine).
			Tooltip(func() string {
				switch conn.Get().Phase {
				case store.Connecting:
					return sb.o.Machine + " · " + locales.StatusConnecting()
				case store.Lost:
					return sb.o.Machine + " · " + locales.StatusDisconnected()
				}
				return sb.o.Machine
			}).
			OnClick(func() { sb.settings("hosts") }).
			Children(func() {
				ui.Box().Style(dot, s.Background(func() s.Color {
					switch conn.Get().Phase {
					case store.Connected:
						return theme.Ok()
					case store.Lost:
						return theme.Err()
					}
					return theme.Text4()
				}))
				ui.Text(sb.o.Machine).Style(machName, s.TextColor(theme.Text))
				if h := sb.o.Hosts; h != nil {
					win := ui.Current().Size()
					ui.Show(func() bool { return len(h.Reports.Get()) > 0 }, func() {
						ui.Text(func() string {
							n := len(h.Reports.Get())
							if win.Get().Width > 0 && win.Get().Width < 1020 {
								return "+" + strconv.Itoa(n)
							}
							return locales.SidebarAndMore(n)
						}).Style(machMore, s.TextColor(theme.Text3))
					})
				}
				ui.Icon(chevronIcon).Style(chevron, s.TextColor(theme.Text3))
			})
		ui.Box().Style(s.Grow(1))
		tip := locales.SettingsTitle()
		if k := sb.key("settings.open"); k != "" {
			tip += " (" + k + ")"
		}
		ui.Box().Style(iconBtn, s.Width(30), s.Height(30), s.TextColor(theme.Text3)).Focusable().Role(ui.RoleButton).Label(locales.SettingsTitle()).Tooltip(tip).
			OnClick(func() { sb.settings("") }).
			Children(func() { ui.Icon(gearIcon).Style(btnIcon, s.Width(16), s.Height(16)) })
	})
}

func (sb *Sidebar) settings(page string) {
	if sb.o.Settings != nil {
		sb.o.Settings(page)
	}
}

func (sb *Sidebar) key(action string) string {
	if sb.o.Key == nil {
		return ""
	}
	return sb.o.Key(action)
}

func call(fn func()) {
	if fn != nil {
		fn()
	}
}
