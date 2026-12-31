// Package actions is the table of what guios2 can do from its command
// palette, its menus and its keys, and the registry that runs each entry.
//
// The table holds the menu commands of main guios (menu ids such as
// "session.new"), the tuios actions it runs by id (idActions, switchActions
// and the digit families), and the commands of the user's config. Each
// entry names the area of guios2 that runs it. An entry runs when a handler
// is registered for it (Registry.Handle), or when the delegate, the tuios
// key router, takes its action. Entries that nothing runs yet show in the
// palette as not available.
package actions

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// Area is the part of guios2 that runs an entry.
type Area string

// Areas of guios2.
const (
	// Shell is the window, the dialogs, the palette and the settings.
	Shell Area = "shell"
	// Terminal is the terminal pane and the tuios key router.
	Terminal Area = "terminal"
	// Sidebar is the sidebar, the rail, the hosts and the workspaces bar.
	Sidebar Area = "sidebar"
	// Agents is the agents view, the inbox and the approvals.
	Agents Area = "agents"
	// Content is the files, the changes, quick look and the browser pane.
	Content Area = "content"
)

// Entry is one thing guios2 can do.
type Entry struct {
	// ID names the entry: a menu id ("session.new"), a tuios action
	// ("kill_session_quit") or "command:" and a command's action.
	ID string
	// Action is the tuios action of the entry, the name config.toml binds,
	// "" for none.
	Action string
	// Title is what the palette shows, Words more words it matches.
	Title, Words string
	// Area is the part of guios2 that runs it.
	Area Area
	// Danger marks an entry that ends work, as closing a session.
	Danger bool
	// Menu is the menu of main guios the entry is in, "" for none.
	Menu string
}

var menuIDs = []struct{ id, menu string }{
	{"settings.open", "app"},
	{"session.new", "session"}, {"session.newHome", "session"}, {"session.newWorktree", "session"},
	{"project.open", "session"}, {"host.add", "session"}, {"palette.open", "session"},
	{"navigator.open", "session"}, {"scrollback.open", "session"},
	{"conversation.resume", "session"}, {"session.attention", "session"}, {"agents.toggle", "session"},
	{"agents.new", "session"}, {"machine.keepAwake", "session"}, {"machine.forwards", "session"},
	{"reply.mention", "session"}, {"reply.preview", "session"}, {"agents.artifacts", "session"},
	{"popup.close", "session"}, {"learn.tour", "view"}, {"learn.tutor", "view"}, {"help.keys", "view"}, {"usage.toggle", "view"},
	{"session.next", "session"}, {"session.previous", "session"}, {"session.rename", "session"},
	{"session.color", "session"}, {"session.space", "session"}, {"space.rename", "session"},
	{"pane.close", "session"}, {"session.close", "session"},
	{"find.open", "edit"}, {"find.next", "edit"}, {"find.previous", "edit"},
	{"pane.new", "pane"}, {"pane.split.right", "pane"}, {"pane.split.down", "pane"},
	{"pane.browser", "pane"}, {"browser.address", "pane"}, {"pane.zoom", "pane"},
	{"pane.stack.with", "pane"}, {"pane.stack.next", "pane"}, {"pane.stack.previous", "pane"}, {"pane.unstack", "pane"},
	{"pane.next", "pane"}, {"pane.previous", "pane"}, {"pane.left", "pane"}, {"pane.right", "pane"}, {"pane.up", "pane"}, {"pane.down", "pane"},
	{"layout.bsp", "layout"}, {"layout.master", "layout"}, {"layout.scrolling", "layout"}, {"layout.floating", "layout"},
	{"layout.next", "layout"}, {"layout.tiling", "layout"}, {"layout.rotate", "layout"}, {"layout.equalize", "layout"},
	{"layout.float", "layout"}, {"layout.save", "layout"}, {"layout.load", "layout"},
	{"layout.master.position", "layout"}, {"layout.master.add", "layout"}, {"layout.master.remove", "layout"},
	{"layout.master.swap", "layout"}, {"layout.master.focus", "layout"},
	{"layout.scroll.width", "layout"}, {"layout.scroll.max", "layout"}, {"layout.scroll.consume", "layout"},
	{"layout.scroll.expel", "layout"}, {"layout.scroll.moveLeft", "layout"}, {"layout.scroll.moveRight", "layout"},
	{"layout.snap.left", "layout"}, {"layout.snap.right", "layout"}, {"layout.snap.full", "layout"}, {"layout.snap.unsnap", "layout"},
	{"workspace.next", "workspace"}, {"workspace.previous", "workspace"}, {"workspace.new", "workspace"},
	{"sidebar.toggle", "view"}, {"changes.toggle", "view"}, {"files.toggle", "view"}, {"rightSidebar.toggle", "view"},
	{"text.bigger", "view"}, {"text.smaller", "view"}, {"text.reset", "view"},
	{"quickTerminal.toggle", "view"}, {"theme.pick", "view"}, {"theme.edit", "view"},
	{"pane.color", "pane"}, {"view.celebrate", "view"},
}

// IDActions are the tuios actions main guios runs by id (action_ids.go).
var IDActions = []string{
	"new_session", "add_machine", "new_agent", "open_mailbox", "theme_picker", "edit_theme",
	"set_accent", "set_session_accent", "last_session", "last_pane", "kill_session_next", "next_host", "prev_host",
	"agent_reply", "agent_review", "agent_snooze", "inbox_ship",
	config.ActionCopyLastOutput, "screenshot_window", "toggle_logs", "debug_prefix_logs", "toggle_tape_manager", "tape_prefix_review",
	"toggle_focus_follows_mouse", "kill_session_quit", "toggle_cache_stats", "debug_prefix_cache",
	"start_screensaver", "debug_prefix_showkeys", "gui_celebrate",
}

// SwitchActions are the tuios actions main guios runs in its key switch.
// GotoActions open the goto picker: everything, the sessions only, the
// workspaces only.
var GotoActions = []string{"goto_picker", "prefix_session_switcher", "prefix_workspace_switcher"}

var SwitchActions = []string{
	"new_window", "close_window", "next_window", "prev_window", "terminal_next_window", "terminal_prev_window",
	"toggle_zoom", "minimize_window", "restore_all", "rename_session", "restart_daemon", "reload_config", "send_prefix",
}

var areas = map[string]Area{
	"settings.open": Shell, "palette.open": Shell, "navigator.open": Shell, "scrollback.open": Terminal,
	"session.new": Shell, "session.newHome": Shell, "session.newWorktree": Shell, "project.open": Shell,
	"conversation.resume": Shell, "learn.tour": Shell, "learn.tutor": Shell, "help.keys": Shell, "usage.toggle": Shell, "agents.new": Shell,
	"session.next": Shell, "session.previous": Shell, "session.rename": Shell, "session.color": Shell,
	"session.space": Shell, "space.rename": Shell, "session.close": Shell,
	"pane.zoom": Shell, "pane.next": Shell, "pane.previous": Shell,
	"pane.left": Shell, "pane.right": Shell, "pane.up": Shell, "pane.down": Shell,
	"layout.save": Shell, "layout.load": Shell,
	"workspace.next": Shell, "workspace.previous": Shell, "workspace.new": Shell,
	"sidebar.toggle": Shell, "text.bigger": Shell, "text.smaller": Shell, "text.reset": Shell,
	"theme.pick": Shell, "theme.edit": Shell, "pane.color": Shell, "view.celebrate": Shell,

	"host.add": Sidebar, "machine.keepAwake": Sidebar, "machine.forwards": Sidebar, "rightSidebar.toggle": Sidebar,

	"session.attention": Agents, "agents.toggle": Agents, "reply.mention": Agents, "reply.preview": Agents, "agents.artifacts": Agents,

	"popup.close": Terminal, "pane.close": Terminal, "find.open": Terminal, "find.next": Terminal, "find.previous": Terminal,
	"pane.new": Terminal, "pane.split.right": Terminal, "pane.split.down": Terminal,
	"pane.stack.with": Terminal, "pane.stack.next": Terminal, "pane.stack.previous": Terminal, "pane.unstack": Terminal,
	"quickTerminal.toggle": Terminal,

	"pane.browser": Content, "browser.address": Content, "changes.toggle": Content, "files.toggle": Content,

	"new_session": Shell, "new_agent": Shell, "theme_picker": Shell, "edit_theme": Shell, "set_accent": Shell,
	"set_session_accent": Shell, "last_session": Shell, "kill_session_next": Shell, "screenshot_window": Shell,
	"toggle_logs": Shell, "debug_prefix_logs": Shell, "toggle_cache_stats": Shell, "debug_prefix_cache": Shell,
	"toggle_focus_follows_mouse": Shell, "kill_session_quit": Shell, "gui_celebrate": Shell,
	"rename_session": Shell, "restart_daemon": Shell, "reload_config": Shell, "toggle_zoom": Shell,
	"add_machine": Sidebar, "next_host": Sidebar, "prev_host": Sidebar,
	"open_mailbox": Agents, "agent_reply": Agents, "agent_review": Agents, "agent_snooze": Agents, "inbox_ship": Agents,
	"toggle_tape_manager": Content, "tape_prefix_review": Content,
	"start_screensaver": Terminal, "debug_prefix_showkeys": Terminal, "new_window": Terminal, "close_window": Terminal,
	"next_window": Shell, "prev_window": Shell, "terminal_next_window": Shell, "terminal_prev_window": Shell,
	"minimize_window": Shell, "restore_all": Shell, "send_prefix": Terminal,
}

var titles = map[string]func() string{
	"settings.open":   locales.ActionSettings,
	"navigator.open":  func() string { return "Pane navigator" },
	"scrollback.open": func() string { return "Scrollback browser" },
	"session.new":     locales.ActionNewSession, "session.newHome": locales.ActionNewSessionHome, "session.newWorktree": locales.ActionNewSessionWorktree,
	"project.open": locales.ActionOpenProject, "host.add": locales.ActionAttachMachine, "palette.open": locales.ActionGoToSession,
	"conversation.resume": locales.ActionResumeConversation, "session.attention": locales.ActionJumpToAttention,
	"agents.toggle": locales.PaletteAgents, "machine.keepAwake": locales.ActionKeepAwake, "machine.forwards": locales.ActionPortForwards,
	"reply.mention": locales.ActionReplyMention, "reply.preview": locales.ActionReplyPreview, "agents.artifacts": locales.ActionAgentArtifacts,
	"popup.close": locales.ActionClosePopup, "learn.tour": locales.ActionLearnTour, "learn.tutor": locales.ActionLearnTutor, "help.keys": locales.HelpTitle, "usage.toggle": locales.UsageShow,
	"view.celebrate": locales.ActionCelebrate, "agents.new": locales.PaletteNewAgent, "session.next": locales.ActionNextSession,
	"session.previous": locales.ActionPreviousSession, "session.rename": locales.ActionRenameSession, "session.color": locales.ActionSessionColor,
	"session.space": locales.ActionMoveToProject, "space.rename": locales.ActionRenameProject, "pane.color": locales.ActionPaneColor,
	"pane.close": locales.PaneClose, "session.close": locales.ActionCloseSession,
	"find.open": locales.ActionFind, "find.next": locales.ActionFindNext, "find.previous": locales.ActionFindPrevious,
	"pane.split.right": locales.ActionSplitRight, "pane.split.down": locales.ActionSplitDown, "pane.browser": locales.ActionNewBrowser,
	"browser.address": locales.ActionOpenLocation, "pane.zoom": locales.ActionZoomPane, "pane.stack.with": locales.ActionStackWith,
	"pane.stack.next": locales.ActionStackNext, "pane.stack.previous": locales.ActionStackPrevious, "pane.unstack": locales.ActionUnstack,
	"pane.next": locales.ActionNextPane, "pane.previous": locales.ActionPreviousPane, "pane.left": locales.ActionPaneLeft,
	"pane.right": locales.ActionPaneRight, "pane.up": locales.ActionPaneAbove, "pane.down": locales.ActionPaneBelow,
	"sidebar.toggle": locales.ActionToggleSidebar, "changes.toggle": locales.ActionToggleChanges, "files.toggle": locales.ActionToggleFiles,
	"rightSidebar.toggle": locales.ActionToggleRightSidebar, "text.bigger": locales.PaletteTextBigger, "text.smaller": locales.PaletteTextSmaller,
	"text.reset": locales.PaletteTextReset, "quickTerminal.toggle": locales.ActionQuickTerminal, "workspace.next": locales.ActionNextWorkspace,
	"layout.bsp": locales.ActionLayoutBsp, "layout.master": locales.ActionLayoutMaster, "layout.scrolling": locales.ActionLayoutScrolling,
	"layout.floating": locales.ActionLayoutFloating, "layout.next": locales.ActionLayoutNext, "layout.tiling": locales.ActionLayoutTiling,
	"layout.rotate": locales.ActionLayoutRotate, "layout.equalize": locales.ActionLayoutEqualize, "layout.save": locales.ActionLayoutSave,
	"layout.load": locales.ActionLayoutLoad, "layout.float": locales.ActionLayoutFloat, "layout.master.position": locales.ActionLayoutMasterPosition,
	"layout.master.add": locales.ActionLayoutMasterAdd, "layout.master.remove": locales.ActionLayoutMasterRemove,
	"layout.master.swap": locales.ActionLayoutMasterSwap, "layout.master.focus": locales.ActionLayoutMasterFocus,
	"layout.scroll.width": locales.ActionLayoutScrollWidth, "layout.scroll.max": locales.ActionLayoutScrollMax,
	"layout.scroll.consume": locales.ActionLayoutScrollConsume, "layout.scroll.expel": locales.ActionLayoutScrollExpel,
	"layout.scroll.moveLeft": locales.ActionLayoutScrollMoveLeft, "layout.scroll.moveRight": locales.ActionLayoutScrollMoveRight,
	"layout.snap.left": locales.ActionLayoutSnapLeft, "layout.snap.right": locales.ActionLayoutSnapRight,
	"layout.snap.full": locales.ActionLayoutSnapFull, "layout.snap.unsnap": locales.ActionLayoutSnapUnsnap,
	"workspace.previous": locales.ActionPreviousWorkspace, "workspace.new": locales.WorkspaceNew,
	"theme.pick": locales.ActionThemePick, "theme.edit": locales.ActionThemeEdit,
}

var danger = map[string]bool{"session.close": true, "kill_session_next": true, "kill_session_quit": true}

func itoa(n int) string { return strconv.Itoa(n) }

// TitleOf returns the title of a menu id or a tuios action.
func TitleOf(id string) string {
	switch id {
	case "last_pane":
		return "Last pane"
	case config.ActionCopyLastOutput:
		return "Copy last command output"
	}
	if t := titles[id]; t != nil {
		return strings.TrimSuffix(t(), "…")
	}
	action := config.CanonicalAction(id)
	if d := config.GUIActionDescriptions()[action]; d != "" {
		return d
	}
	if d := config.ActionDescriptions()[action]; d != "" {
		return d
	}
	return strings.ReplaceAll(action, "_", " ")
}

// Catalog returns every entry, in the order the palette lists them: the
// menu commands, the workspace families, the tuios actions by id, and the
// digit families. Commands of the config come from Commands.
func Catalog() []Entry {
	var out []Entry
	seen := map[string]bool{}
	add := func(e Entry) {
		if seen[e.ID] {
			return
		}
		seen[e.ID] = true
		if e.Title == "" {
			e.Title = TitleOf(e.ID)
		}
		if e.Area == "" {
			e.Area = areas[e.ID]
		}
		if e.Area == "" {
			e.Area = Shell
		}
		e.Danger = e.Danger || danger[e.ID]
		e.Words = strings.TrimSpace(e.Action + " " + strings.ReplaceAll(e.Action, "_", " ") + " " + config.ActionDescriptions()[e.Action] + " " + e.Words)
		out = append(out, e)
	}
	for _, m := range menuIDs {
		add(Entry{ID: m.id, Action: guiAction(m.id), Menu: m.menu})
	}
	for n := 1; n <= 9; n++ {
		add(Entry{ID: "workspace." + itoa(n), Action: "switch_workspace_" + itoa(n), Menu: "workspace", Area: Shell,
			Title: locales.ActionGoToWorkspace(itoa(n))})
	}
	for n := 1; n <= 9; n++ {
		add(Entry{ID: "pane.workspace." + itoa(n), Action: "move_and_follow_" + itoa(n), Menu: "workspace", Area: Terminal,
			Title: locales.ActionMovePaneToWorkspace(itoa(n))})
	}
	for _, a := range slices.Concat(IDActions, SwitchActions) {
		add(Entry{ID: a, Action: a})
	}
	for _, a := range GotoActions {
		add(Entry{ID: a, Action: a, Area: Shell, Title: config.ActionDescriptions()[a]})
	}
	for n := 1; n <= 9; n++ {
		add(Entry{ID: "switch_session_" + itoa(n), Action: "switch_session_" + itoa(n), Area: Shell,
			Title: strings.Replace(config.ActionDescriptions()["switch_session_"+itoa(n)], "%d", itoa(n), 1)})
	}
	return out
}

func guiAction(id string) string {
	if a, ok := config.GUIMenuIDs()[id]; ok {
		return a
	}
	return id
}

// Commands returns an entry for each command of the config
// ([keybindings.commands]), id "command:" and its action.
func Commands(cfg *config.UserConfig) []Entry {
	if cfg == nil {
		return nil
	}
	var out []Entry
	for _, c := range cfg.Keybindings.Commands() {
		out = append(out, Entry{ID: "command:" + c.Action(), Action: c.Action(), Title: c.Label(), Area: Shell,
			Words: "command " + c.ResolvedType() + " " + c.Command + " " + c.Description})
	}
	return out
}
