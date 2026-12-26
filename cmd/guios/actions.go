package main

import (
	"runtime"
	"strings"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/plugins/updater"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func (a *App) run(id string, args map[string]string) {
	a.tourSaw(id)
	if a.ck.open {
		switch id {
		case "pane.new", "pane.split.right", "pane.split.down", "gui_split_root_right", "gui_split_root_down",
			"session.new", "session.newHome", "session.newWorktree":
			a.closeCockpit()
		}
	}
	s := a.session(a.selected)
	switch id {
	case "settings.open":
		a.openSettings("")
	case "theme.pick":
		a.openSettings("appearance")
	case "theme.edit":
		a.editTheme(a.seenDark)
	case "session.color":
		a.chooseSessionAccent()
	case "session.space":
		a.chooseProject()
	case "space.rename":
		a.renameProjectOf()
	case "pane.color":
		a.choosePaneAccent()
	case "cli.install":
		a.installCLI()
	case "app.quitAll":
		a.quitAndEnd()
	case "session.new":
		switch dir := args["dir"]; {
		case dir != "":
			a.newSessionIn(a.selectedHost(), dir)
		default:
			a.newSession(args["project"])
		}
	case "session.newHome":
		if h := a.selectedHost(); h.remote() {
			a.newSessionIn(h, "~")
		} else {
			a.newSessionIn(h, proto.Home())
		}
	case "session.newWorktree":
		a.newWorktreeSession()
	case "project.open":
		a.openProject()
	case "host.add":
		a.openSettings("hosts")
	case "palette.open":
		a.openPalette()
	case "conversation.resume":
		a.openConversations()
	case "session.attention":
		a.jumpToAttention()
	case "agents.toggle":
		a.toggleCockpit()
	case "machine.keepAwake":
		a.cycleKeepAwake()
	case "machine.forwards":
		a.openForwards()
	case "reply.mention":
		a.startMention()
	case "reply.preview":
		a.previewReply()
	case "agents.artifacts":
		a.openArtifacts()
	case "popup.close":
		a.closePopup()
	case "learn.tour":
		a.startTour()
	case "learn.tutor":
		a.openTutor()
	case "agents.new":
		if b := a.ck.tabs.board; a.ck.open && a.ck.view == viewBoard && b != nil {
			if t, ok := b.card(b.sel); ok {
				a.newAgentFor(t)
				return
			}
		}
		a.newAgent()
	case "session.next":
		a.selectOffset(1)
	case "session.previous":
		a.selectOffset(-1)
	case "session.rename":
		a.startRename(a.selected)
	case "pane.restart":
		if s != nil {
			a.restartSession(a.focusOf(s))
		}
	case "pane.close":
		a.closeFocused()
	case "session.close":
		a.closeSession(a.selected, true)
	case "gui_copy_mode":
		a.openCopyMode()
	case "gui_keys":
		a.openHelp()
	case "gui_switcher", "gui_switcher_back":
		a.recentPane(s, id == "gui_switcher_back")
	case "gui_pane_picker":
		a.runKeyAction("display_panes")
	case "toggle_multifocus_active":
		a.toggleMultifocus()
	case "gui_reopen_closed":
		if p := a.closedPane; s != nil && p.Split == s.ID {
			a.closedPane = proto.CreateParams{}
			a.split(s, p)
		}
	case "gui_split_root_down", "gui_split_root_right":
		if s != nil {
			a.split(s, proto.CreateParams{Split: s.ID, Direction: strings.TrimPrefix(id, "gui_split_"), Dir: s.WorkDir()})
		}
	case "swap_left", "swap_right", "swap_up", "swap_down":
		a.swapDirection(s, strings.TrimPrefix(id, "swap_"))
	case "gui_resize_left", "gui_resize_right", "gui_resize_up", "gui_resize_down":
		a.resizeDirection(s, strings.TrimPrefix(id, "gui_resize_"))
	case "find.open":
		if v := a.viewOf(s); v != nil && a.paneTarget().viewer {
			a.findInViewer(v)
			break
		}
		a.openFind()
	case "find.next":
		a.findStep(false)
	case "find.previous":
		a.findStep(true)
	case "pane.new":
		if s == nil {
			a.run("session.new", args)
			return
		}
		a.splitPane(s, "", "")
	case "pane.split.right":
		if s == nil {
			a.run("session.new", args)
			return
		}
		a.splitPane(s, "", "right")
	case "pane.split.down":
		a.splitPane(s, "", "down")
	case "pane.browser":
		a.openBrowser(args["url"])
	case "browser.address":
		a.focusAddress()
	case "pane.zoom":
		a.zoomPane(s, "")
	case "pane.stack.with":
		a.stackWith()
	case "pane.stack.next":
		a.stackStep(1)
	case "pane.stack.previous":
		a.stackStep(-1)
	case "pane.unstack":
		a.unstackFocused()
	case "pane.next":
		a.cyclePane(1)
	case "pane.previous":
		a.cyclePane(-1)
	case "pane.left", "pane.right", "pane.up", "pane.down":
		a.focusDirection(id[len("pane."):])
	case "layout.bsp", "layout.master", "layout.scrolling", "layout.floating":
		a.arrange(s, "mode", func(p *proto.ArrangeParams) { p.Mode = layoutModes[id] })
	case "layout.next":
		a.arrange(s, "next", nil)
	case "layout.tiling":
		a.arrange(s, "tiling", nil)
	case "layout.rotate":
		a.arrange(s, "rotate", nil)
	case "layout.save":
		a.saveLayout()
	case "layout.load":
		a.openLayouts()
	case "layout.equalize":
		a.arrange(s, "equalize", nil)
	case "layout.float":
		a.arrange(s, "float", nil)
	case "layout.master.position", "layout.master.add", "layout.master.remove", "layout.master.swap":
		a.arrange(s, strings.TrimPrefix(id, "layout."), nil)
	case "layout.master.focus":
		if s != nil && s.LayoutMode == "master-stack" && len(s.Panes) > 0 {
			a.setFocus(s, paneOrder(s)[0])
			a.focusTerminal()
		}
	case "layout.scroll.width", "layout.scroll.max", "layout.scroll.consume", "layout.scroll.expel", "layout.scroll.moveLeft", "layout.scroll.moveRight":
		a.arrange(s, strings.TrimPrefix(id, "layout."), nil)
	case "layout.snap.left", "layout.snap.right", "layout.snap.full", "layout.snap.unsnap":
		if s != nil && s.LayoutMode != "floating" {
			a.toast(locales.LayoutSnapNeedsFloating())
			break
		}
		a.arrange(s, "snap", func(p *proto.ArrangeParams) { p.Mode = strings.TrimPrefix(id, "layout.snap.") })
	case "workspace.next":
		a.stepWorkspace(s, 1)
	case "workspace.previous":
		a.stepWorkspace(s, -1)
	case "workspace.new":
		a.newWorkspace(s)
	case "workspace.1", "workspace.2", "workspace.3", "workspace.4", "workspace.5", "workspace.6", "workspace.7", "workspace.8", "workspace.9":
		a.showWorkspace(s, int(id[len(id)-1]-'0'))
	case "pane.workspace.1", "pane.workspace.2", "pane.workspace.3", "pane.workspace.4", "pane.workspace.5", "pane.workspace.6", "pane.workspace.7", "pane.workspace.8", "pane.workspace.9":
		if s != nil && a.focusOf(s) != "" {
			a.call(s.ID, "workspace", proto.WorkspaceParams{Session: s.ID, Pane: a.focusOf(s), Workspace: int(id[len(id)-1] - '0'), Follow: true}, nil)
		}
	case "send_to_workspace_1", "send_to_workspace_2", "send_to_workspace_3", "send_to_workspace_4", "send_to_workspace_5", "send_to_workspace_6", "send_to_workspace_7", "send_to_workspace_8", "send_to_workspace_9":
		a.movePaneTo(s, "", int(id[len(id)-1]-'0'))
	case "sidebar.toggle":
		a.toggleSidebar()
	case "changes.toggle":
		a.toggleSide(sideChanges)
	case "files.toggle":
		a.toggleSide(sideFiles)
	case "rightSidebar.toggle":
		a.toggleRight()
	case "text.bigger":
		a.zoom(1, false)
	case "text.smaller":
		a.zoom(-1, false)
	case "text.reset":
		a.zoom(0, true)
	case quickAction:
		a.toggleQuick()
	case "view.celebrate":
		a.celebrate(true)
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *App) item(id string) *mygo.MenuItem {
	act, _ := findMenuAction(id)
	return &mygo.MenuItem{
		Label:       actionTitle(id),
		Accelerator: a.accelerator(act),
		ID:          guiAction(id),
		Click: func(*mygo.MenuItem, *mygo.Window) {
			if (id == "pane.close" || id == "session.close") && a.setWin != nil && mygo.FocusedWindow() == a.setWin {
				a.setWin.Close()
				return
			}
			if fastActions[id] && a.win != nil {
				a.run(id, nil)
				a.win.Invalidate()
				return
			}
			a.update(func() { a.run(id, nil) })
		},
	}
}

var fastActions = func() map[string]bool {
	m := map[string]bool{"sidebar.toggle": true, "workspace.next": true, "workspace.previous": true}
	for n := 1; n <= 9; n++ {
		m["workspace."+itoa(n)] = true
	}
	return m
}()

var actionTitles = map[string]func() string{
	"settings.open":           locales.ActionSettings,
	"cli.install":             locales.ActionInstallCli,
	"app.quitAll":             locales.ActionQuitAll,
	"session.new":             locales.ActionNewSession,
	"session.newHome":         locales.ActionNewSessionHome,
	"session.newWorktree":     locales.ActionNewSessionWorktree,
	"project.open":            locales.ActionOpenProject,
	"host.add":                locales.ActionAttachMachine,
	"palette.open":            locales.ActionGoToSession,
	"conversation.resume":     locales.ActionResumeConversation,
	"session.attention":       locales.ActionJumpToAttention,
	"agents.toggle":           locales.ActionAgents,
	"machine.keepAwake":       locales.ActionKeepAwake,
	"machine.forwards":        locales.ActionPortForwards,
	"reply.mention":           locales.ActionReplyMention,
	"reply.preview":           locales.ActionReplyPreview,
	"agents.artifacts":        locales.ActionAgentArtifacts,
	"popup.close":             locales.ActionClosePopup,
	"learn.tour":              locales.ActionLearnTour,
	"learn.tutor":             locales.ActionLearnTutor,
	"view.celebrate":          locales.ActionCelebrate,
	"agents.new":              locales.ActionNewAgent,
	"session.next":            locales.ActionNextSession,
	"session.previous":        locales.ActionPreviousSession,
	"session.rename":          locales.ActionRenameSession,
	"session.color":           locales.ActionSessionColor,
	"session.space":           locales.ActionMoveToProject,
	"space.rename":            locales.ActionRenameProject,
	"pane.color":              locales.ActionPaneColor,
	"pane.restart":            locales.ActionRestartPane,
	"pane.close":              locales.ActionClose,
	"session.close":           locales.ActionCloseSession,
	"find.open":               locales.ActionFind,
	"find.next":               locales.ActionFindNext,
	"find.previous":           locales.ActionFindPrevious,
	"pane.split.right":        locales.ActionSplitRight,
	"pane.split.down":         locales.ActionSplitDown,
	"pane.browser":            locales.ActionNewBrowser,
	"browser.address":         locales.ActionOpenLocation,
	"pane.zoom":               locales.ActionZoomPane,
	"pane.stack.with":         locales.ActionStackWith,
	"pane.stack.next":         locales.ActionStackNext,
	"pane.stack.previous":     locales.ActionStackPrevious,
	"pane.unstack":            locales.ActionUnstack,
	"pane.next":               locales.ActionNextPane,
	"pane.previous":           locales.ActionPreviousPane,
	"pane.left":               locales.ActionPaneLeft,
	"pane.right":              locales.ActionPaneRight,
	"pane.up":                 locales.ActionPaneAbove,
	"pane.down":               locales.ActionPaneBelow,
	"sidebar.toggle":          locales.ActionToggleSidebar,
	"changes.toggle":          locales.ActionToggleChanges,
	"files.toggle":            locales.ActionToggleFiles,
	"rightSidebar.toggle":     locales.ActionToggleRightSidebar,
	"text.bigger":             locales.ActionBigger,
	"text.smaller":            locales.ActionSmaller,
	"text.reset":              locales.ActionActualSize,
	quickAction:               locales.ActionQuickTerminal,
	"workspace.next":          locales.ActionNextWorkspace,
	"layout.bsp":              locales.ActionLayoutBsp,
	"layout.master":           locales.ActionLayoutMaster,
	"layout.scrolling":        locales.ActionLayoutScrolling,
	"layout.floating":         locales.ActionLayoutFloating,
	"layout.next":             locales.ActionLayoutNext,
	"layout.tiling":           locales.ActionLayoutTiling,
	"layout.rotate":           locales.ActionLayoutRotate,
	"layout.equalize":         locales.ActionLayoutEqualize,
	"layout.save":             locales.ActionLayoutSave,
	"layout.load":             locales.ActionLayoutLoad,
	"layout.float":            locales.ActionLayoutFloat,
	"layout.master.position":  locales.ActionLayoutMasterPosition,
	"layout.master.add":       locales.ActionLayoutMasterAdd,
	"layout.master.remove":    locales.ActionLayoutMasterRemove,
	"layout.master.swap":      locales.ActionLayoutMasterSwap,
	"layout.master.focus":     locales.ActionLayoutMasterFocus,
	"layout.scroll.width":     locales.ActionLayoutScrollWidth,
	"layout.scroll.max":       locales.ActionLayoutScrollMax,
	"layout.scroll.consume":   locales.ActionLayoutScrollConsume,
	"layout.scroll.expel":     locales.ActionLayoutScrollExpel,
	"layout.scroll.moveLeft":  locales.ActionLayoutScrollMoveLeft,
	"layout.scroll.moveRight": locales.ActionLayoutScrollMoveRight,
	"layout.snap.left":        locales.ActionLayoutSnapLeft,
	"layout.snap.right":       locales.ActionLayoutSnapRight,
	"layout.snap.full":        locales.ActionLayoutSnapFull,
	"layout.snap.unsnap":      locales.ActionLayoutSnapUnsnap,
	"workspace.previous":      locales.ActionPreviousWorkspace,
	"workspace.new":           locales.WorkspaceNew,
	"theme.pick":              locales.ActionThemePick,
	"theme.edit":              locales.ActionThemeEdit,
}

func init() {
	for n := 1; n <= 9; n++ {
		actionTitles["workspace."+itoa(n)] = func() string { return locales.ActionGoToWorkspace(itoa(n)) }
		actionTitles["pane.workspace."+itoa(n)] = func() string { return locales.ActionMovePaneToWorkspace(itoa(n)) }
	}
}

func actionTitle(id string) string {
	if t, ok := actionTitles[id]; ok {
		return t()
	}
	action := guiAction(id)
	if d := config.GUIActionDescriptions()[action]; d != "" {
		return d
	}
	if d := config.ActionDescriptions()[action]; d != "" {
		return tuiDesc(action, d)
	}
	return action
}

func (a *App) accelerator(act menuAction) string {
	if a.ss.recording != "" || act.global {
		return ""
	}
	return a.actionKeys(act.id)
}

func (a *App) items(menu string, groups ...[]string) []*mygo.MenuItem {
	var out []*mygo.MenuItem
	for i, g := range groups {
		if i > 0 {
			out = append(out, mygo.Separator())
		}
		for _, id := range g {
			out = append(out, a.item(id))
		}
	}
	return out
}

func (a *App) menu() *mygo.Menu {
	return a.buildMenu(updater.MenuItem())
}

func (a *App) buildMenu(update *mygo.MenuItem) *mygo.Menu {
	appMenu := []*mygo.MenuItem{{Role: mygo.RoleAbout}, update, mygo.Separator(), a.item("settings.open"), a.item("cli.install"),
		mygo.Separator(), {Role: mygo.RoleHide}, {Role: mygo.RoleHideOthers}, {Role: mygo.RoleUnhide}, mygo.Separator(),
		{Label: locales.MenuQuitApp(mygo.App.Name()), ID: "gui_quit", Accelerator: a.actionKeys("gui_quit"), ToolTip: locales.MenuQuitTip(), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		a.item("app.quitAll")}
	kero := &mygo.MenuItem{Role: mygo.RoleAppMenu, Submenu: appMenu}
	if runtime.GOOS != "darwin" {
		kero = &mygo.MenuItem{Label: "guios", Submenu: []*mygo.MenuItem{a.item("settings.open"), a.item("cli.install"), mygo.Separator(),
			{Label: locales.MenuQuit(), ID: "gui_quit", Accelerator: a.actionKeys("gui_quit"), ToolTip: locales.MenuQuitTip(), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
			a.item("app.quitAll")}}
	}
	view := append(a.items("View", []string{"sidebar.toggle", "rightSidebar.toggle", "changes.toggle", "files.toggle"}, []string{"text.bigger", "text.smaller", "text.reset"}, []string{"theme.pick", "theme.edit"}, []string{quickAction, "view.celebrate"}, []string{"gui_keys", "learn.tour", "learn.tutor"}),
		mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleToggleFullScreen})
	if inspectorWanted {
		view = append(view, &mygo.MenuItem{Role: mygo.RoleToggleDevTools})
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		kero,
		{Label: locales.MenuSession(), Submenu: a.items("Session",
			[]string{"session.new", "session.newHome", "session.newWorktree", "project.open", "host.add", "machine.forwards"},
			[]string{"palette.open", "conversation.resume", "session.attention", "agents.toggle", "agents.new", "session.next", "session.previous"},
			[]string{"reply.mention", "reply.preview", "agents.artifacts"},
			[]string{"session.rename", "session.color", "session.space", "space.rename", "pane.restart"},
			[]string{"popup.close", "pane.close", "session.close"})},
		{Role: mygo.RoleEditMenu, Submenu: append([]*mygo.MenuItem{{Role: mygo.RoleUndo}, {Role: mygo.RoleRedo}, mygo.Separator(),
			{Role: mygo.RoleCut}, {ID: "gui_copy", Role: mygo.RoleCopy, Accelerator: a.actionKeys("gui_copy")}, {ID: "gui_paste", Role: mygo.RolePaste, Accelerator: a.actionKeys("gui_paste")}, {Role: mygo.RoleSelectAll}, mygo.Separator()},
			a.items("Edit", []string{"gui_copy_mode", "find.open", "find.next", "find.previous"})...)},
		{Label: locales.MenuPane(), Submenu: a.items("Pane",
			[]string{"pane.new", "pane.split.right", "pane.split.down"},
			[]string{"gui_split_root_right", "gui_split_root_down", "gui_reopen_closed"},
			[]string{"gui_switcher", "gui_switcher_back", "gui_pane_picker", "toggle_multifocus_active"},
			[]string{"swap_left", "swap_right", "swap_up", "swap_down"},
			[]string{"gui_resize_left", "gui_resize_right", "gui_resize_up", "gui_resize_down"},
			[]string{"pane.browser", "browser.address"},
			[]string{"pane.zoom", "pane.color"},
			[]string{"pane.stack.with", "pane.stack.next", "pane.stack.previous", "pane.unstack"},
			[]string{"pane.next", "pane.previous", "pane.left", "pane.right", "pane.up", "pane.down"})},
		{Label: locales.MenuLayout(), Submenu: a.layoutMenu()},
		{Label: locales.MenuWorkspace(), Submenu: a.workspaceMenu()},
		{Label: locales.MenuView(), Submenu: view},
		{Role: mygo.RoleWindowMenu},
	})
}

var layoutModes = map[string]string{
	"layout.bsp": "bsp", "layout.master": "master-stack", "layout.scrolling": "scrolling", "layout.floating": "floating",
}

func (a *App) layoutMenu() []*mygo.MenuItem {
	items := a.items("Layout",
		[]string{"layout.bsp", "layout.master", "layout.scrolling", "layout.floating", "layout.next", "layout.tiling"},
		[]string{"layout.rotate", "layout.equalize", "layout.float"},
		[]string{"layout.save", "layout.load"})
	return append(items, mygo.Separator(),
		&mygo.MenuItem{Label: locales.MenuLayoutMaster(), Submenu: a.items("Layout",
			[]string{"layout.master.position", "layout.master.add", "layout.master.remove", "layout.master.swap", "layout.master.focus"})},
		&mygo.MenuItem{Label: locales.MenuLayoutScrolling(), Submenu: a.items("Layout",
			[]string{"layout.scroll.width", "layout.scroll.max", "layout.scroll.consume", "layout.scroll.expel", "layout.scroll.moveLeft", "layout.scroll.moveRight"})},
		&mygo.MenuItem{Label: locales.MenuLayoutFloating(), Submenu: a.items("Layout",
			[]string{"layout.snap.left", "layout.snap.right", "layout.snap.full", "layout.snap.unsnap"})})
}

func (a *App) workspaceMenu() []*mygo.MenuItem {
	var show, move, send []string
	for n := 1; n <= 9; n++ {
		show = append(show, "workspace."+itoa(n))
		send = append(send, "send_to_workspace_"+itoa(n))
		move = append(move, "pane.workspace."+itoa(n))
	}
	items := a.items("Workspace", []string{"workspace.next", "workspace.previous", "workspace.new"}, show)
	return append(items, mygo.Separator(), &mygo.MenuItem{Label: locales.MenuMovePaneToWorkspace(), Submenu: a.items("Workspace", move, send)})
}

func (a *App) keys(id string) string {
	return glyphs(a.actionKeys(id))
}

func (a *App) tip(title, id string) string {
	if k := a.keys(id); k != "" {
		return title + " (" + k + ")"
	}
	return title
}

func (a *App) menuShortcut(it *ui.MenuItem, id string) *ui.MenuItem {
	keys := a.actionKeys(id)
	if keys == "" {
		return it
	}
	parts := strings.Split(keys, "+")
	var mods ui.Modifiers
	for _, p := range parts[:len(parts)-1] {
		switch strings.ToLower(p) {
		case "cmdorctrl", "commandorcontrol":
			mods |= ui.Cmd
		case "cmd", "command", "super", "meta", "win":
			mods |= ui.Super
		case "ctrl", "control":
			mods |= ui.Ctrl
		case "alt", "option":
			mods |= ui.Alt
		case "shift":
			mods |= ui.Shift
		}
	}
	for k, name := range keyNames {
		if strings.EqualFold(name, parts[len(parts)-1]) {
			return it.Shortcut(mods, k)
		}
	}
	return it
}
