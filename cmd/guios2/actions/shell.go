package actions

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

// Deps are what the shell's handlers act on.
type Deps struct {
	Store *store.Store
	// Ask shows a question (dialog.Asker.Ask).
	Ask func(dialog.Ask)
	// Notify shows a short message.
	Notify func(text string)
	// Sidebar tells whether the sidebar shows.
	Sidebar *ui.Signal[bool]
	// Settings is the settings file. A change is saved.
	Settings *ui.Signal[settings.Settings]
	// Config returns the tuios config, Reload reads it again.
	Config func() *config.UserConfig
	Reload func()
	// Palette opens the command palette, Goto the goto picker with a
	// query typed.
	Palette func()
	Goto    func(query string)
	// OpenSettings opens the settings window at a page, "" for the last
	// one.
	OpenSettings func(page string)
	// NewAgent opens the new agent dialog.
	NewAgent func()
	// Quit quits the app, RestartDaemon starts the tuios daemon again.
	Quit          func()
	RestartDaemon func() error
	// Post runs fn on the main thread, from another goroutine.
	Post func(fn func())
	// SetPaneAccent sets or clears a pane's accent color override.
	SetPaneAccent func(paneID, accent string)
}

// Handlers are the handlers of the shell: sessions, the panes and
// layouts of the stage, workspaces, text size, the settings toggles and
// the commands of the config. View keeps what they follow, as the session
// shown last: call it once in the window's view.
type Handlers struct {
	d         Deps
	last      string
	focusHist []string
	focusPos  int
	curWS     map[string]int
	lastWS    map[string]int
}

// NewHandlers registers the shell's handlers in r.
func NewHandlers(r *Registry, d Deps) *Handlers {
	sh := &Handlers{d: d, focusPos: -1, curWS: map[string]int{}, lastWS: map[string]int{}}
	sh.register(r)
	return sh
}

// View follows the session the stage shows, for last_session, and the focused
// pane history for gui_switcher.
func (sh *Handlers) View() {
	ui.Watch(sh.d.Store.Selected.Get, func(id, prev string) {
		if prev != "" && prev != id {
			sh.last = prev
		}
	})
	ui.Effect(func() {
		sess := sh.d.Store.Session(sh.d.Store.Selected.Get())
		if sess == nil {
			return
		}
		if ws := sess.Workspace.Get(); ws > 0 {
			if prev, ok := sh.curWS[sess.ID]; ok && prev != ws {
				sh.lastWS[sess.ID] = prev
			}
			sh.curWS[sess.ID] = ws
		}
		f := sess.Focus.Get()
		if f == "" {
			return
		}
		if sh.focusPos >= 0 && sh.focusPos < len(sh.focusHist) && sh.focusHist[sh.focusPos] == f {
			return
		}
		sh.focusHist = append(sh.focusHist, f)
		if len(sh.focusHist) > 32 {
			sh.focusHist = sh.focusHist[len(sh.focusHist)-32:]
		}
		sh.focusPos = len(sh.focusHist) - 1
	})
}

func (sh *Handlers) cur() *store.Session {
	st := sh.d.Store
	return st.Session(st.Selected.Peek())
}

func (sh *Handlers) with(fn func(s *store.Session, focus string)) func() {
	return func() {
		if s := sh.d.Store.Active(); s != nil {
			fn(s, s.Focus.Peek())
		}
	}
}

func (sh *Handlers) under(fn func(s *store.Session, focus string)) func() {
	return func() {
		if s := sh.cur(); s != nil {
			fn(s, s.Focus.Peek())
		}
	}
}

func (sh *Handlers) after(what string) func(error) {
	return func(err error) {
		if err != nil && sh.d.Post != nil {
			sh.d.Post(func() { sh.d.Notify(what + ": " + err.Error()) })
		}
	}
}

func (sh *Handlers) register(r *Registry) {
	st := sh.d.Store
	r.Handle(func() { sh.d.Palette() }, "palette.open")
	if sh.d.OpenSettings != nil {
		r.Handle(func() { sh.d.OpenSettings("") }, "settings.open")
	}
	r.Handle(sh.stepSession(1), "session.next")
	r.Handle(sh.stepSession(-1), "session.previous")
	r.Handle(sh.under(func(s *store.Session, _ string) { sh.closeSession(s, true) }), "session.close", "kill_session_next")
	r.Handle(sh.endAndQuit, "kill_session_quit")
	r.Handle(sh.rename, "session.rename", "rename_session")
	r.Handle(func() { sh.NewSession("") }, "session.new", "new_session")
	r.Handle(sh.NewHomeSession, "session.newHome")
	r.Handle(sh.NewWorktreeSession, "session.newWorktree", "new_worktree")
	if sh.d.NewAgent != nil {
		r.Handle(sh.d.NewAgent, "agents.new", "new_agent")
	}
	if sh.d.Goto != nil {
		r.Handle(func() { sh.d.Goto("") }, "goto_picker")
		r.Handle(func() { sh.d.Goto("# ") }, "prefix_session_switcher")
		r.Handle(func() { sh.d.Goto("! ") }, "prefix_workspace_switcher")
	}
	r.Handle(sh.restartDaemon, "restart_daemon")
	r.Handle(func() {
		if sh.d.Reload != nil {
			sh.d.Reload()
		}
		sh.d.Notify("The tuios config is read again.")
	}, "reload_config")
	r.Handle(func() {
		if sh.last == "" || st.Session(sh.last) == nil {
			sh.d.Notify(locales.KeysNoLastSession())
			return
		}
		st.Select(sh.last)
	}, "last_session")
	r.Handle(func() { sh.d.Sidebar.Set(!sh.d.Sidebar.Peek()) }, "sidebar.toggle", "prefix_toggle_sidebar")
	r.Handle(sh.with(func(s *store.Session, f string) {
		st.Split(s.ID, f, "right")
	}), "pane.split.right")
	r.Handle(sh.with(func(s *store.Session, f string) { st.Split(s.ID, f, "") }), "pane.new", "new_window", "smart_split")
	r.Handle(sh.with(func(s *store.Session, f string) {
		st.Split(s.ID, f, "down")
	}), "pane.split.down")
	r.Handle(sh.with(func(s *store.Session, _ string) {
		d := s.Data.Peek()
		st.SplitWith(proto.CreateParams{Split: s.ID, Direction: "root_right", Dir: d.WorkDir()}, sh.after("Split"))
	}), "gui_split_root_right")
	r.Handle(sh.with(func(s *store.Session, _ string) {
		d := s.Data.Peek()
		st.SplitWith(proto.CreateParams{Split: s.ID, Direction: "root_down", Dir: d.WorkDir()}, sh.after("Split"))
	}), "gui_split_root_down")
	r.Handle(sh.with(func(s *store.Session, f string) {
		at := f
		if at == "" {
			at = s.ID
		}
		st.SplitWith(proto.CreateParams{Split: at, Direction: "right", URL: proto.BlankURL}, sh.after("New browser pane"))
	}), "pane.browser")
	r.Handle(sh.with(func(s *store.Session, _ string) {
		p, ok := st.LastClosedPane(s.ID)
		if !ok {
			sh.d.Notify("No window closed in this session yet.")
			return
		}
		st.ClearLastClosedPane(s.ID)
		st.SplitWith(p, sh.after("Reopen the window"))
	}), "gui_reopen_closed")
	r.Handle(sh.with(func(s *store.Session, _ string) { st.LastPane(s.ID) }), "last_pane")
	r.Handle(sh.stepRecentPane(-1), "gui_switcher")
	r.Handle(sh.stepRecentPane(1), "gui_switcher_back")
	r.Handle(sh.renameFocusedPane, "prefix_rename_window", "window_prefix_rename")
	r.Handle(sh.under(func(s *store.Session, _ string) {
		sh.RenameWorkspace(s.ID, s.Workspace.Peek())
	}), "workspace_prefix_rename")
	r.Handle(sh.openProjectFolder, "project.open")
	r.Handle(sh.moveSessionSpace, "session.space")
	r.Handle(sh.renameSessionSpace, "space.rename")
	r.Handle(sh.chooseSessionAccent, "session.color", "set_session_accent")
	r.Handle(sh.choosePaneAccent, "pane.color", "set_accent")
	r.Handle(sh.stackWithNeighbor, "pane.stack.with")
	r.Handle(sh.stepStack(1), "pane.stack.next")
	r.Handle(sh.stepStack(-1), "pane.stack.previous")
	r.Handle(sh.with(func(s *store.Session, f string) {
		if f != "" {
			st.Arrange(proto.ArrangeParams{Session: s.ID, Op: "unstack", Pane: f})
		}
	}), "pane.unstack")
	r.Handle(sh.with(func(s *store.Session, f string) {
		if f == "" {
			return
		}
		st.VerbRaw(s.ID, "screenshot", map[string]any{"window": f}, func(raw json.RawMessage, err error) {
			if sh.d.Post == nil {
				return
			}
			var res struct {
				Path string `json:"path"`
			}
			_ = json.Unmarshal(raw, &res)
			sh.d.Post(func() {
				if err != nil {
					sh.d.Notify("Screenshot failed: " + err.Error())
					return
				}
				if res.Path != "" {
					sh.d.Notify("Saved screenshot to " + res.Path)
					return
				}
				sh.d.Notify("Saved the screenshot.")
			})
		})
	}), "screenshot_window", "prefix_screenshot")
	r.Handle(sh.with(func(s *store.Session, f string) {
		if f != "" {
			st.RestartPane(f, sh.after("Restart window"))
		}
	}), "pane.restart", "gui_restart_pane")
	r.Handle(sh.with(func(s *store.Session, f string) {
		if f != "" {
			st.ClosePane(f)
		}
	}), "pane.close", "close_window")
	r.Handle(sh.with(func(s *store.Session, f string) {
		if f != "" {
			st.Zoom(s.ID, f)
		}
	}), "pane.zoom", "toggle_zoom")
	r.Handle(sh.cyclePane(1), "pane.next", "next_window")
	r.Handle(sh.cyclePane(-1), "pane.previous", "prev_window")
	r.Handle(sh.with(func(s *store.Session, _ string) { st.CycleColumn(s.ID, 1) }), "terminal_next_window")
	r.Handle(sh.with(func(s *store.Session, _ string) { st.CycleColumn(s.ID, -1) }), "terminal_prev_window")
	for _, dir := range []string{"left", "right", "up", "down"} {
		d := dir
		r.Handle(sh.with(func(s *store.Session, _ string) { st.FocusDirection(s.ID, d) }), "pane."+d)
		r.Handle(sh.with(func(s *store.Session, _ string) { st.SwapDirection(s.ID, d) }), "swap_"+d)
		r.Handle(sh.with(func(s *store.Session, f string) {
			if f != "" {
				st.ResizePane(s.ID, f, d)
			}
		}), "gui_resize_"+d)
	}
	arrange := func(op string, set func(p *proto.ArrangeParams)) func() {
		return sh.with(func(s *store.Session, f string) {
			p := proto.ArrangeParams{Session: s.ID, Op: op, Pane: f}
			if set != nil {
				set(&p)
			}
			st.Arrange(p)
		})
	}
	for id, mode := range map[string]string{"layout.bsp": "bsp", "layout.master": "master-stack", "layout.scrolling": "scrolling", "layout.floating": "floating"} {
		r.Handle(arrange("mode", func(p *proto.ArrangeParams) { p.Mode = mode }), id)
	}
	for id, op := range map[string]string{"layout.next": "next", "layout.tiling": "tiling", "layout.rotate": "rotate",
		"layout.equalize": "equalize", "layout.float": "float", "minimize_window": "minimize"} {
		r.Handle(arrange(op, nil), id)
	}
	r.Handle(arrange("restore", func(p *proto.ArrangeParams) { p.Pane = "" }), "restore_all")
	for _, id := range []string{"layout.master.position", "layout.master.add", "layout.master.remove", "layout.master.swap",
		"layout.scroll.width", "layout.scroll.max", "layout.scroll.consume", "layout.scroll.expel",
		"layout.scroll.moveLeft", "layout.scroll.moveRight"} {
		r.Handle(arrange(strings.TrimPrefix(id, "layout."), nil), id)
	}
	for _, id := range []string{"layout.snap.left", "layout.snap.right", "layout.snap.full", "layout.snap.unsnap"} {
		where := strings.TrimPrefix(id, "layout.snap.")
		r.Handle(sh.with(func(s *store.Session, f string) {
			switch {
			case st.SnapPane(s.ID, f, where):
			case where == "left" || where == "right":
				st.FocusDirection(s.ID, where)
			default:
				sh.d.Notify(locales.LayoutSnapNeedsFloating())
			}
		}), id)
	}
	r.Handle(sh.with(func(s *store.Session, _ string) {
		if s.LayoutMode.Peek() == "master-stack" {
			if ids := s.Panes.Peek(); len(ids) > 0 {
				st.FocusPane(s.ID, ids[0])
			}
		}
	}), "layout.master.focus")
	r.Handle(sh.with(func(s *store.Session, f string) {
		st.GrowPaneTo(s.ID, f, true, 50)
	}), "resize_width_50")
	r.Handle(sh.with(func(s *store.Session, f string) {
		st.GrowPaneTo(s.ID, f, false, 50)
	}), "resize_height_50")
	r.Handle(sh.under(func(s *store.Session, _ string) {
		cur := s.Workspace.Peek()
		target := sh.lastWS[s.ID]
		if target == 0 || target == cur {
			for _, w := range s.Workspaces.Peek() {
				if w.N != cur && w.Panes > 0 {
					target = w.N
					break
				}
			}
		}
		if target > 0 && target != cur {
			st.ShowWorkspace(s.ID, target)
		}
	}), "last_workspace")
	r.Handle(sh.with(func(s *store.Session, _ string) {
		ws := s.Workspace.Peek()
		panes := slices.Clone(s.Panes.Peek())
		sh.d.Ask(dialog.Ask{
			Icon:    dialog.IconClose,
			Title:   "Close workspace " + strconv.Itoa(ws) + "?",
			Detail:  "This closes every window in workspace " + strconv.Itoa(ws) + ".",
			Action:  "Close workspace",
			Destroy: true,
			Run: func() {
				for _, pid := range panes {
					st.ClosePane(pid)
				}
			},
		})
	}), "close_workspace")
	r.Handle(sh.stepWorkspace(1), "workspace.next")
	r.Handle(sh.stepWorkspace(-1), "workspace.previous")
	r.Handle(sh.under(func(s *store.Session, _ string) {
		for n := 1; n <= 9; n++ {
			used := slices.ContainsFunc(s.Workspaces.Peek(), func(w proto.Workspace) bool { return w.N == n && w.Panes > 0 })
			if !used && n != s.Workspace.Peek() {
				st.ShowWorkspace(s.ID, n)
				return
			}
		}
	}), "workspace.new")
	for n := 1; n <= 9; n++ {
		ws := n
		r.Handle(sh.with(func(s *store.Session, _ string) { st.ShowWorkspace(s.ID, ws) }), "workspace."+strconv.Itoa(ws), "switch_workspace_"+strconv.Itoa(ws))
		r.Handle(sh.with(func(s *store.Session, f string) {
			if f != "" && ws != s.Workspace.Peek() {
				st.MovePane(s.ID, f, ws)
			}
		}), "send_to_workspace_"+strconv.Itoa(ws))
		r.Handle(sh.with(func(s *store.Session, f string) {
			if f != "" && ws != s.Workspace.Peek() {
				st.MovePaneAndFollow(s.ID, f, ws)
			}
		}), "pane.workspace."+strconv.Itoa(ws))
		r.Handle(func() {
			if ids := st.Sessions.Peek(); ws <= len(ids) {
				st.Select(ids[ws-1])
			}
		}, "switch_session_"+strconv.Itoa(ws))
	}
	r.Handle(sh.textSize(1), "text.bigger")
	r.Handle(sh.textSize(-1), "text.smaller")
	r.Handle(sh.textSize(0), "text.reset")
	r.Handle(func() {
		s := sh.d.Settings.Peek().Clone()
		s.FocusFollowsMouse = !s.FocusFollowsMouse
		sh.save(s)
		if s.FocusFollowsMouse {
			sh.d.Notify(locales.KeysFocusFollowsMouseOn())
		} else {
			sh.d.Notify(locales.KeysFocusFollowsMouseOff())
		}
	}, "toggle_focus_follows_mouse")
	if sh.d.Config != nil {
		r.Command = sh.runCommand
	}
}

func (sh *Handlers) save(s settings.Settings) {
	sh.d.Settings.Set(s)
	if err := settings.Save(s); err != nil {
		sh.d.Notify(locales.ToastSaveSettingsFailed(err.Error()))
	}
}

func (sh *Handlers) textSize(step int) func() {
	return func() {
		s := sh.d.Settings.Peek().Clone()
		if step == 0 {
			s.FontSize = settings.Default().FontSize
		} else {
			s.FontSize = min(max(s.FontSize+float32(step), 8), 36)
		}
		if s.FontSize != sh.d.Settings.Peek().FontSize {
			sh.save(s)
		}
	}
}

func (sh *Handlers) stepSession(d int) func() {
	return func() {
		st := sh.d.Store
		ids := st.Sessions.Peek()
		if len(ids) < 2 {
			return
		}
		i := max(slices.Index(ids, st.Selected.Peek()), 0)
		st.Select(ids[(i+d+len(ids))%len(ids)])
	}
}

func (sh *Handlers) cyclePane(d int) func() {
	return sh.with(func(s *store.Session, _ string) { sh.d.Store.CyclePane(s.ID, d) })
}

func (sh *Handlers) stepWorkspace(d int) func() {
	return sh.under(func(s *store.Session, _ string) {
		ws := s.Workspaces.Peek()
		i := slices.IndexFunc(ws, func(w proto.Workspace) bool { return w.N == s.Workspace.Peek() })
		if i < 0 || len(ws) < 2 {
			return
		}
		sh.d.Store.ShowWorkspace(s.ID, ws[(i+d+len(ws))%len(ws)].N)
	})
}

func busy(s *store.Session) bool {
	switch s.Status.Peek() {
	case proto.Working, proto.Waiting:
		return true
	}
	return false
}

func (sh *Handlers) closeSession(s *store.Session, ask bool) {
	id := s.ID
	if ask && sh.d.Settings.Peek().ConfirmClose && busy(s) {
		sh.d.Ask(dialog.Ask{
			Icon:  dialog.IconTrash,
			Title: locales.ConfirmCloseTitle(s.Name.Peek()), Detail: locales.ConfirmCloseSessionDetail(s.Data.Peek().Process),
			Action: "Kill session", Destroy: true,
			Run: func() { sh.d.Store.CloseSession(id) },
		})
		return
	}
	sh.d.Store.CloseSession(id)
}

func (sh *Handlers) endAndQuit() {
	s := sh.cur()
	if s == nil {
		return
	}
	id := s.ID
	sh.d.Ask(dialog.Ask{
		Icon:  dialog.IconClose,
		Title: locales.KeysEndAndQuitTitle(s.Name.Peek()), Detail: locales.KeysEndAndQuitDetail(),
		Action: locales.KeysEndAndQuitAction(), Destroy: true,
		Run: func() {
			sh.d.Store.CloseSession(id)
			sh.d.Quit()
		},
	})
}

func (sh *Handlers) rename() {
	if s := sh.cur(); s != nil {
		sh.RenameSession(s.ID)
	}
}

// RenameSession asks for a new name of the session id.
func (sh *Handlers) RenameSession(id string) {
	s := sh.d.Store.Session(id)
	if s == nil {
		return
	}
	old := s.Name.Peek()
	sh.d.Ask(dialog.Ask{
		Title: "Rename the session " + old + "?", Subtitle: s.Project.Peek(),
		Action: "Rename", Value: old, Placeholder: old,
		RunText: func(name string) {
			if name = strings.TrimSpace(name); name != "" && name != old {
				sh.d.Store.Rename(id, name, sh.after(locales.ActionRenameSession()))
			}
		},
	})
}

// RenameWorkspace asks for a name of workspace n of the session id. An
// empty name gives the workspace its number back.
func (sh *Handlers) RenameWorkspace(id string, n int) {
	s := sh.d.Store.Session(id)
	if s == nil {
		return
	}
	cur := ""
	for _, w := range s.Workspaces.Peek() {
		if w.N == n {
			cur = w.Name
		}
	}
	sh.d.Ask(dialog.Ask{
		Title: locales.PromptRenameWorkspace(strconv.Itoa(n)), Subtitle: s.Name.Peek(), Detail: locales.PromptRenameWorkspaceDetail(),
		Action: "Rename", Value: cur, Placeholder: strconv.Itoa(n),
		RunText: func(name string) {
			if name = strings.TrimSpace(name); name != cur {
				sh.d.Store.RenameWorkspace(id, n, name, sh.after(locales.PromptRenameWorkspace(strconv.Itoa(n))))
			}
		},
	})
}

// NewWorktreeSession asks for a branch and makes a session in a new git
// worktree of the folder of the session shown.
func (sh *Handlers) NewWorktreeSession() {
	s := sh.cur()
	if s == nil {
		sh.d.Notify(locales.SpawnNoRepo())
		return
	}
	d := s.Data.Peek()
	p := proto.CreateParams{Project: d.Project, After: s.ID, Dir: d.WorktreeDir(), Cols: d.Cols, Rows: d.Rows}
	detail := locales.WorktreeDetailDefault()
	if sh.d.Settings.Peek().WorktreeBase == "current" {
		p.Base, detail = "HEAD", locales.WorktreeDetailCurrent()
	}
	sh.d.Ask(dialog.Ask{
		Icon: dialog.IconPlus, Title: locales.WorktreeTitle(), Subtitle: s.Name.Peek(), Detail: detail,
		Action: locales.WorktreeCreate(), Placeholder: locales.WorktreeBranch(),
		RunText: func(branch string) {
			if branch = strings.TrimSpace(branch); branch != "" {
				p.Worktree = branch
				sh.d.Store.CreateSession(p, sh.after(locales.ActionNewSessionWorktree()))
			}
		},
	})
}

// NewHomeSession makes a session in the home folder.
func (sh *Handlers) NewHomeSession() {
	p := proto.CreateParams{Dir: proto.Home()}
	if s := sh.cur(); s != nil {
		d := s.Data.Peek()
		p.Project, p.After, p.Cols, p.Rows = d.Project, s.ID, d.Cols, d.Rows
	}
	sh.d.Store.CreateSession(p, sh.after(locales.ActionNewSessionHome()))
}

// NewSession makes a session named name ("" for a name the daemon picks)
// next to the session shown, in its project. Where it starts follows the
// new-session-directory setting. The stage shows it once the daemon
// reports it.
func (sh *Handlers) NewSession(name string) {
	p := proto.CreateParams{Name: name}
	if s := sh.cur(); s != nil {
		d := s.Data.Peek()
		p.Project, p.After, p.Cols, p.Rows = d.Project, s.ID, d.Cols, d.Rows
		if sh.d.Settings.Peek().NewSessionDir == "current" {
			p.Dir = d.WorkDir()
		}
	}
	if sh.d.Settings.Peek().NewSessionDir == "home" || p.Project == "" {
		p.Dir = proto.Home()
	}
	sh.d.Store.CreateSession(p, sh.after(locales.ActionNewSession()))
}

func (sh *Handlers) restartDaemon() {
	sh.d.Ask(dialog.Ask{
		Icon:  dialog.IconWarn,
		Title: locales.ConfirmRestartServiceTitle(), Detail: locales.PaletteRestartServiceDetail(),
		Action: locales.CommonRestartService(),
		Run: func() {
			if sh.d.RestartDaemon == nil {
				return
			}
			go func() {
				if err := sh.d.RestartDaemon(); err != nil {
					sh.d.Post(func() { sh.d.Notify(PlainErr(err)) })
				}
			}()
		},
	})
}

const popupBox = "popup-"

// ScratchFor is the scratch terminal of a name, by the config: the one of
// [scratch], or the one of a command entry. A name the config does not have
// gives the default size.
func ScratchFor(cfg *config.UserConfig, name string) store.Scratch {
	if cfg == nil {
		cfg = &config.UserConfig{}
	}
	sc := store.Scratch{Name: name, Title: name}
	if name == config.DefaultScratchName {
		sc.Width, sc.Height = cfg.Scratch.WidthSpec(), cfg.Scratch.HeightSpec()
		return sc
	}
	entry, popup := strings.CutPrefix(name, popupBox)
	for _, key := range []string{name, entry} {
		c, ok := cfg.Keybindings.CommandFor(config.CommandActionPrefix + key)
		if ok && (c.ResolvedType() == config.CommandTypeScratch || popup && c.ResolvedType() == config.CommandTypePopup) {
			sc.Title, sc.Width, sc.Height = c.Label(), c.WidthSpec(), c.HeightSpec()
			break
		}
	}
	return sc
}

func commandArgv(line, session, pane, dir string) []string {
	argv := []string{"env", envvars.Session + "=" + session, "TUIOS_ACTIVE_PANE_CWD=" + dir}
	if pane != "" {
		argv = append(argv, "TUIOS_ACTIVE_PANE_ID="+pane)
	}
	return append(argv, "/bin/sh", "-c", line)
}

func (sh *Handlers) runCommand(action string) {
	cfg := sh.d.Config()
	if cfg == nil {
		return
	}
	c, ok := cfg.Keybindings.CommandFor(action)
	if !ok {
		return
	}
	s := sh.d.Store.Active()
	if s == nil {
		sh.d.Notify(locales.LauncherNoSession())
		return
	}
	focus := s.Focus.Peek()
	dir := ""
	if p := sh.d.Store.Pane(focus); p != nil {
		d := p.Data.Peek()
		dir = d.WorkDir()
	}
	name, label, line := sh.cur().Name.Peek(), c.Label(), strings.TrimSpace(c.Command)
	fail := func(err error) {
		if err != nil {
			sh.d.Post(func() { sh.d.Notify(locales.CommandEntryFailed(label, err.Error())) })
		}
	}
	box := func(group string, withCmd bool) {
		sc := store.Scratch{Name: group, Title: label, Width: c.WidthSpec(), Height: c.HeightSpec()}
		if withCmd {
			sc.Command = commandArgv(line, name, focus, dir)
		}
		sh.d.Store.ToggleScratch(s.ID, sc, func(err error) { sh.d.Notify(PlainErr(err)) })
	}
	switch c.ResolvedType() {
	case config.CommandTypePane:
		args := map[string]any{"name": label, "command": commandArgv(line, name, focus, dir), "cwd": dir}
		if s != sh.cur() {
			args["workspace"] = s.Workspace.Peek()
		}
		sh.d.Store.Verb(s.ID, "new-window", args, fail)
	case config.CommandTypeScratch:
		box(c.ResolvedName(), line != "")
	case config.CommandTypeShell:
		cmd := exec.Command("/bin/sh", "-c", line)
		cmd.Env = append(cmd.Environ(), envvars.Session+"="+name, "TUIOS_ACTIVE_PANE_CWD="+dir, "TUIOS_ACTIVE_PANE_ID="+focus)
		cmd.Dir = dir
		if err := cmd.Start(); err != nil {
			sh.d.Notify(locales.CommandEntryFailed(label, err.Error()))
			return
		}
		go func() { _ = cmd.Wait() }()
		sh.d.Notify(locales.CommandEntryRan(label))
	case config.CommandTypePluginAction:
		sh.d.Notify("Plugin actions are not available here.")
	default:
		box(popupBox+c.ResolvedName(), true)
	}
}
