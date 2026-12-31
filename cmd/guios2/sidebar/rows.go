package sidebar

import (
	"runtime"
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

// Row heights of the Iris sidebar, in DIPs.
const (
	SessionRow = 38
	PaneRow    = 32
)

var (
	list       = s.Of(s.Grow(1), s.MinHeight(38), s.Width(s.Fill))
	item       = s.Of(s.Width(s.Fill), s.Radius(10))
	itemOpen   = s.Of(s.Padding(0, 0, 8, 0))
	panesWrap  = s.Of(s.Width(s.Fill), s.Padding(2, 0, 0, 18))
	panesTrack = s.Of(s.Width(s.Fill), s.BorderWidth(0, 0, 0, 1.5), s.Padding(0, 0, 0, 6))
	sessRow    = s.Of(s.Direction(s.Horizontal), s.Height(SessionRow), s.Padding(0, 10), s.Gap(10), s.Align(s.Center), s.Radius(9), s.Cursor(s.CursorPointer))
	name       = s.Of(s.FontSize(14), s.FontWeight(s.Semibold), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
	meta       = s.Of(s.FontSize(12.5), s.SingleLine(true), s.Shrink(2), s.MinWidth(0), s.Ellipsis("…"))
	spacer     = s.Of(s.Grow(1), s.MinWidth(0))
	count      = s.Of(s.FontSize(12.5), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
	rename     = s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(13.5), s.FontWeight(s.Medium), s.Height(26), s.Padding(0, 6), s.Radius(6))
	paneRow    = s.Of(s.Direction(s.Horizontal), s.Height(PaneRow), s.Padding(0, 10, 0, 10), s.Gap(8), s.Align(s.Center), s.Radius(8), s.Cursor(s.CursorPointer))
	paneIcon   = s.Of(s.Width(16), s.Height(16), s.NoShrink(true))
	tileFace   = s.Of(s.Width(16), s.Height(16), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
	tileIcon   = s.Of(s.Width(10), s.Height(10))
	paneName   = s.Of(s.FontSize(13.5), s.FontWeight(s.Medium), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
	detail     = s.Of(s.FontSize(12.5), s.SingleLine(true), s.Shrink(2), s.MinWidth(0), s.MaxWidth(110), s.Ellipsis("…"))
	stateText  = s.Of(s.FontSize(12.5), s.SingleLine(true), s.NoShrink(true))
	minRow     = s.Of(s.Direction(s.Horizontal), s.Height(26), s.Padding(0, 10, 0, 10), s.Gap(6), s.Align(s.Center), s.Radius(8), s.Cursor(s.CursorPointer))
	minText    = s.Of(s.FontSize(12.5), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
)

func (sb *Sidebar) sessionList() {
	sel := ui.NewSelector[string](sb.st.Selected)
	ui.Box().Style(list, s.Overflow(s.Clip)).Children(func() {
		ui.List(sb.st.Sessions, func(id string) string { return id }, func(id string, _ ui.ListRow) {
			sb.sessionItem(id, sel)
		}).EstimatedRowHeight(SessionRow).Label(locales.PaletteSessions()).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Text(locales.SidebarNoSessions()).Style(meta, s.Padding(6, 10), s.TextColor(theme.Text3))
		})
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(22)).Draw(func(p *ui.Painter, r ui.Rect) {
			bg := theme.SidebarBg()
			p.FillGradient(r, ui.LinearGradient{From: bg.Alpha(0), To: bg, Angle: 180}, 0)
		})
	})
}

func (sb *Sidebar) sessionItem(id string, sel *ui.Selector[string]) {
	sess := sb.st.Session(id)
	if sess == nil {
		return
	}
	shown := ui.NewMemo(func() bool { return sel.Is(id) || sb.st.WaitingSession.Get() == id })
	ui.Column().Style(item,
		s.Background(func() s.Color {
			if shown.Get() {
				return theme.SessionCard()
			}
			return s.Transparent
		}),
		s.Dynamic(func() s.Attr {
			if shown.Get() {
				return itemOpen
			}
			return s.Attr{}
		}),
	).Children(func() {
		ui.Show(sess.Offline.Get, func() {
			ui.Column().Style(s.Height(SessionRow), s.Padding(0, 10), s.Justify(s.Center), s.Width(s.Fill)).Children(func() {
				ui.Text(sess.Caption).Style(name, s.TextColor(theme.Text2))
				ui.Text("Reconnecting").Style(meta, s.TextColor(theme.Text3))
			})
		}, func() { sb.sessionRow(sess, shown) })
		ui.Show(shown.Get, func() {
			ui.Column().Style(panesWrap).Children(func() {
				ui.Column().Style(panesTrack, s.BorderColor(theme.AccentLine)).Children(func() { sb.paneRows(sess) })
			})
		})
	})
}

func (sb *Sidebar) sessionRow(sess *store.Session, shown *ui.Memo[bool]) {
	id := sess.ID
	c := ui.Current()
	editing := ui.NewMemo(func() bool { return sb.renaming.Get() == id })
	exited := ui.NewMemo(func() bool { return sess.Status.Get() == proto.Exited })
	panes := ui.NewMemo(func() int { return len(sess.Panes.Get()) })
	tip := ui.NewMemo(func() string { return sessionTip(sess.Data.Get()) })
	ui.Row().Style(sessRow, s.Dynamic(func() s.Attr {
		if shown.Get() {
			return s.Attr{}
		}
		return hover
	})).Focusable().Role(ui.RoleButton).Label(sess.Caption).Tooltip(tip.Get).
		OnClick(func() { sb.st.Select(id) }).
		OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
				sb.renaming.Set(id)
			}
		}).
		ContextMenu(menu.Of(func(m *ui.Menu) { sb.sessionMenu(m, c, sess) })).
		Children(func() {
			glyph(sb.st, sess)
			ui.Show(editing.Get, func() { sb.renameInput(sess) }, func() {
				ui.Text(sess.Caption).Style(name, s.TextColor(func() s.Color {
					if exited.Get() {
						return theme.Text3()
					}
					if shown.Get() {
						return theme.AccentText()
					}
					return theme.Text()
				}))
				ui.Text(func() string {
					proj := projectLabel(sess.Project.Get())
					if strings.EqualFold(proj, sess.Name.Peek()) {
						return ""
					}
					return proj
				}).Style(meta, s.TextColor(theme.Text3))
				ui.Box().Style(spacer)
				ui.Text(func() string { return strconv.Itoa(panes.Get()) }).Style(count, s.TextColor(func() s.Color {
					if shown.Get() {
						return theme.AccentText()
					}
					return theme.Text3()
				}))
			})
		})
}

func projectLabel(id string) string {
	if i := strings.LastIndexByte(id, '/'); i >= 0 {
		id = id[i+1:]
	}
	if id == "sessions" {
		return ""
	}
	return id
}

func sessionTip(d proto.Session) string {
	tip := proto.ShortDir(d.WorkDir())
	if d.Process != "" {
		tip = d.Process + " · " + tip
	}
	if d.Message != "" {
		tip = strings.Join(strings.Fields(d.Message), " ") + "\n" + tip
	}
	return tip
}

func (sb *Sidebar) renameInput(sess *store.Session) {
	id := sess.ID
	buf := ui.NewSignal(sess.Name.Peek())
	done := false
	commit := func(keep bool) {
		if done {
			return
		}
		done = true
		if keep {
			sb.st.Rename(id, strings.TrimSpace(buf.Peek()), nil)
		}
		if sb.renaming.Peek() == id {
			sb.renaming.Set("")
		}
	}
	in := ui.TextInputBase(buf).OnSubmit(func() { commit(true) })
	in.Style(rename, s.Background(theme.Well), s.TextColor(theme.Text)).Label(locales.SessionRename()).
		OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key == ui.KeyEscape {
				commit(false)
				return true
			}
			return false
		}).
		OnFocus(func(on bool) {
			if !on {
				commit(true)
			}
		}).
		AutoFocus()
	in.SetTextSelection(0, len(buf.Peek()))
}

func (sb *Sidebar) sessionMenu(m *ui.Menu, c *ui.Context, sess *store.Session) {
	id := sess.ID
	d := sess.Data.Peek()
	it := m.Item(locales.SessionRename()).OnClick(func() { sb.renaming.Set(id) })
	if k := sb.key("session.rename"); k != "" {
		it.Trailing(k)
	}
	m.Submenu("Session color", func(m *ui.Menu) {
		cur := sess.Accent.Peek()
		m.Item(locales.AccentNone()).Checked(cur == "").OnClick(func() { sb.st.SetSessionAccent(id, "") })
		m.Separator()
		for _, n := range accentNames {
			m.Item(accentLabels[n]()).Checked(cur != "" && sameAccent(cur, n)).OnClick(func() { sb.st.SetSessionAccent(id, n) })
		}
	})
	if sb.o.Run != nil {
		m.Item("Note…").OnClick(func() { sb.st.Select(id); sb.o.Run("set_note") })
		m.Item("New worktree…").OnClick(func() { sb.st.Select(id); sb.o.Run("session.newWorktree") })
	}
	if d.Status == proto.Exited {
		m.Item(locales.CommonRestart()).OnClick(func() { sb.st.RestartSession(id) })
	}
	m.Separator()
	m.Item(locales.SessionCopyId()).OnClick(func() { c.WriteClipboard(id) })
	dir := d.WorkDir()
	m.Item(locales.SessionCopyDirectory()).Disabled(dir == "").OnClick(func() { c.WriteClipboard(dir) })
	m.Item(locales.SessionRevealIn(fileManager())).Disabled(dir == "").OnClick(func() { c.OpenURL("file://" + dir) })
	m.Separator()
	m.Item("Kill session").OnClick(func() { sb.closeSession(id) }).Danger()
}

func fileManager() string {
	switch runtime.GOOS {
	case "darwin":
		return "Finder"
	case "windows":
		return "Explorer"
	}
	return "Files"
}

func (sb *Sidebar) closeSession(id string) {
	sess := sb.st.Session(id)
	if sess == nil {
		return
	}
	if busy(sess.Data.Peek()) {
		sb.closing.Set(id)
		return
	}
	sb.st.CloseSession(id)
}

func busy(d proto.Session) bool {
	for _, p := range d.Panes {
		if p.Running {
			return true
		}
	}
	return d.Running
}

func (sb *Sidebar) closeDialog() {
	open := ui.NewSignal(false)
	ui.Watch(sb.closing.Get, func(id, _ string) { open.Set(id != "") })
	ui.Watch(open.Get, func(on, _ bool) {
		if !on && sb.closing.Peek() != "" {
			sb.closing.Set("")
		}
	})
	title := func() string {
		if sess := sb.st.Session(sb.closing.Get()); sess != nil {
			return locales.ConfirmCloseTitle(sess.Name.Get())
		}
		return ""
	}
	message := func() string {
		if sess := sb.st.Session(sb.closing.Get()); sess != nil {
			return locales.ConfirmCloseSessionDetail(sess.Data.Get().Process)
		}
		return ""
	}
	ui.Show(open.Get, func() {
		ui.AlertDialog(open, title, message,
			ui.AlertButton{Label: locales.ActionCloseSession(), Destructive: true, OnClick: func() { sb.st.CloseSession(sb.closing.Peek()) }},
			ui.AlertButton{Label: locales.CommonCancel()},
		)
	})
}

func (sb *Sidebar) paneRows(sess *store.Session) {
	ui.For(sess.Panes, func(id string) string { return id }, func(id string) {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			ui.Show(sess.Offline.Get, func() {
				if p := sb.st.Pane(id); p != nil {
					ui.Text(p.Title).Style(paneName, s.Height(PaneRow), s.Padding(6, 10), s.TextColor(theme.Text3))
				}
			}, func() { sb.paneRow(sess, id); sb.subagentRows(id) })
		})
	})
	sb.minimizedRows(sess)
}

func (sb *Sidebar) paneRow(sess *store.Session, id string) {
	p := sb.st.Pane(id)
	if p == nil {
		return
	}
	focused := ui.NewMemo(func() bool { return sess.Focus.Get() == id })
	shell := ui.NewMemo(func() string {
		title := p.Title.Get()
		proc := p.Process.Get()
		if proc != "" && proc != "sleep" && !proto.IsShellName(proc) && !strings.EqualFold(proc, title) {
			return proc
		}
		dir := p.Dir.Get()
		sd := sess.Data.Get()
		sessDir := proto.ShortDir(sd.WorkDir())
		if dir != "" && dir != sessDir {
			folder := proto.DirName(dir)
			if folder != "" && !strings.EqualFold(folder, title) {
				return folder
			}
		}
		return ""
	})
	ui.Row().Style(paneRow, hover).Focusable().Role(ui.RoleButton).Label(p.Title).Tooltip(p.Dir).
		OnClick(func() {
			sb.st.Select(sess.ID)
			sb.st.FocusPane(sess.ID, id)
		}).
		ContextMenu(menu.Of(func(m *ui.Menu) {
			if sb.o.PaneMenu != nil {
				sb.o.PaneMenu(m, sess.ID, id)
			}
		})).
		Children(func() {
			paneTile(p, focused)
			ui.Text(p.Title).Style(paneName, s.TextColor(func() s.Color {
				if focused.Get() {
					return theme.AccentText()
				}
				return theme.Text2()
			}))
			ui.Box().Style(spacer)
			ui.Dynamic(func() {
				if sb.o.AgentState != nil {
					if lbl, st, ok := sb.o.AgentState(id); ok {
						switch {
						case st == proto.Waiting:
							ui.Text(lbl).Style(stateText, s.FontWeight(s.Medium), s.TextColor(theme.Need))
						case st == proto.Failed:
							ui.Text(lbl).Style(stateText, s.TextColor(theme.Err))
						case st == proto.Working:
							ui.Text(lbl).Style(stateText, s.TextColor(theme.AccentText))
						case lbl == "Done":
							ui.Text(lbl).Style(stateText, s.TextColor(theme.Ok))
						default:
							ui.Text(shell.Get).Style(detail, s.TextColor(func() s.Color {
								if focused.Get() {
									return theme.Text2()
								}
								return theme.Text3()
							}))
						}
						return
					}
				}
				switch sb.st.PaneStatus(id) {
				case proto.Waiting:
					ui.Text(locales.StatusNeedsYou()).Style(stateText, s.FontWeight(s.Medium), s.TextColor(theme.Need))
				case proto.Failed:
					ui.Text(locales.StatusFailed()).Style(stateText, s.TextColor(theme.Err))
				case proto.Working:
					ui.Text(locales.StatusWorking()).Style(stateText, s.TextColor(theme.AccentText))
				default:
					ui.Text(shell.Get).Style(detail, s.TextColor(func() s.Color {
						if focused.Get() {
							return theme.Text2()
						}
						return theme.Text3()
					}))
				}
			})
		})
}

func paneTileKind(agent, proc string) string {
	if agent != "" {
		return "agent"
	}
	low := strings.ToLower(proc)
	switch {
	case strings.Contains(low, "test") || strings.Contains(low, "watch"):
		return "test"
	case strings.Contains(low, "serve") || strings.Contains(low, "server") || strings.Contains(low, "4040"):
		return "server"
	}
	return "shell"
}

func paneTile(p *store.Pane, focused ui.Reader[bool]) {
	kind := ui.NewMemo(func() string { return paneTileKind(p.Agent.Get(), p.Process.Get()+" "+p.Title.Get()) })
	ui.DynamicOn(kind.Get, func(k string) {
		switch k {
		case "agent":
			ui.Icon(sparkleIcon).Style(paneIcon, s.TextColor(theme.AccentText))
		case "test":
			ui.Icon(checkIcon).Style(paneIcon, s.TextColor(theme.Ok))
		case "server":
			ui.Icon(pulseIcon).Style(paneIcon, s.TextColor(theme.Text3))
		default:
			ui.Icon(promptIcon).Style(paneIcon, s.TextColor(func() s.Color {
				if focused.Get() {
					return theme.AccentText()
				}
				return theme.Text3()
			}))
		}
	})
}

func (sb *Sidebar) minimizedRows(sess *store.Session) {
	mins := ui.NewMemoFunc(func() []proto.Pane { return sess.Data.Get().Minimized }, sameMinimized)
	open := ui.NewSignal(false)
	ui.Show(func() bool { return len(mins.Get()) > 0 }, func() {
		label := func() string { return locales.SidebarMinimized(strconv.Itoa(len(mins.Get()))) }
		ui.Row().Style(minRow, hover).Focusable().Role(ui.RoleButton).Label(label).Tooltip(locales.SidebarMinimizedTip()).
			OnClick(func() { open.Set(!open.Peek()) }).
			Children(func() {
				ui.Icon(chevronRight).Style(chevron, s.TextColor(theme.Text3), s.Dynamic(func() s.Attr {
					if open.Get() {
						return s.Rotate(90)
					}
					return s.Attr{}
				}))
				ui.Text(label).Style(minText, s.TextColor(theme.Text3))
			})
		ui.Show(open.Get, func() {
			ui.For(mins, func(p proto.Pane) string { return p.ID }, func(p proto.Pane) {
				pid, title := p.ID, p.PaneName()
				ui.Row().Style(minRow, hover, s.PaddingStart(58)).Focusable().Role(ui.RoleButton).Label(locales.SidebarRestorePane(title)).
					OnClick(func() { sb.st.RestorePane(sess.ID, pid) }).
					Children(func() {
						ui.Text(title).Style(minText, s.TextColor(theme.Text2))
					})
			})
		})
	})
}

func sameMinimized(a, b []proto.Pane) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].PaneName() != b[i].PaneName() {
			return false
		}
	}
	return true
}
