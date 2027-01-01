package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/loginenv"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

const paletteCategoryAgents = "Agents"

const paletteReviewName = "Agents: Review changes of the focused pane"

// ConfigReloadedMsg carries a config parsed by the file watcher goroutine so it
// can be applied on the Bubble Tea goroutine. The watcher must not touch the
// appearance globals directly (the render loop reads them concurrently); it
// delivers this message via the program's Send instead, and Update applies it
// with ApplyReloadedConfig.
type ConfigReloadedMsg struct {
	Config *config.UserConfig
}

// ConfigReloadFailedMsg says the config file on disk cannot be used. The
// running config stands, and the client says so on screen.
//
// The watcher used to write this to the log and stop there, so a typo in the
// file meant every later save was ignored for a reason nobody could see.
type ConfigReloadFailedMsg struct {
	Err error
}

// ApplyReloadedConfig puts a config read from disk into force. It is the one
// path for both ways in: the file watcher and the palette's "Reload config".
//
// The file wins. Everything the file names replaces what is running, including
// a beam somebody switched on with a key, because that is what the sidebar and
// the pane gap on this same path already do and two rules would be worse than
// one. What the file does not name is untouched: the focused pane, the mode,
// where the beam is pointing, and whether this session may write the file at
// all.
//
// A config that arrives this way is not the person's word: a process in a
// pane can write the file. So a new or changed hook in it waits (see
// hook_reload.go). ReloadConfigAsked is the way in that can turn one on.
func (m *OS) ApplyReloadedConfig(cfg *config.UserConfig) tea.Cmd {
	return m.applyReloadedConfig(cfg, false)
}

func (m *OS) applyReloadedConfig(cfg *config.UserConfig, byPerson bool) tea.Cmd {
	if cfg == nil {
		return nil
	}
	if m.ReloadFilter != nil {
		cfg = m.ReloadFilter(cfg)
	}
	cfg.KeepHolds(m.UserConfig)
	loginenv.Drop(config.UnsetEnvNames(cfg.Daemon.UnsetEnv))
	m.reloadHooks(cfg, byPerson)
	config.ApplyAppearanceConfig(m.overrides.Config(cfg), &m.Settings)
	m.ListKeys = config.ListKeymap(cfg)
	m.detectDisplayRate(true)
	m.keepSessionSidebar(false)
	m.applyAppearanceLive(true)
	cmd := m.ReloadDockComponents(cfg)
	m.keepsSwitchFrames()
	m.pruneOrphanScratches()
	if m.KeybindRegistry != nil {
		m.KeybindRegistry.Reload(cfg)
		m.keybinds.report = m.buildKeybindReport()
		m.keybinds.filtered = nil
	}
	m.PruneKeyModes()
	m.spotlight.on = cfg.Spotlight.IsEnabled()
	cmd = batchCmds(cmd, m.applyAgentsSwitch())
	m.MarkAllDirty()
	return cmd
}

// CommandPaletteItem represents a single command in the command palette.
type CommandPaletteItem struct {
	Name string // Display name: "Split horizontal"
	// Shortcut is the row's right-hand meta slot, in muted ink. For a command it
	// is the key that runs it ("prefix+v"); for a row whose consequence is
	// heavier than the palette's usual jump it is that consequence in words
	// ("switches session"), since a row with no key still owes the user a warning.
	Shortcut string
	// Bind names the action whose current key fills an empty Shortcut.
	Bind     string
	Category string // "Window", "Layout", "Session", "Navigation", "Clipboard"
	// Also is another name the row is found by, matched like Name but never
	// drawn. It holds the tmux word for the row, so a tmux user who types
	// "new pane" finds "New window": a tuios window is a tmux pane.
	Also string
	// Match holds the byte offsets in Name that the live query matched, filled
	// in by FilterCommandPalette so the renderer can underline them without
	// running the matcher a second time. Nil when nothing was typed, and for a
	// row admitted on its Category alone.
	Match []int
	// AgentState marks a session/window entry whose Name carries an agent-state
	// glyph (sessionPaletteLabel), so the renderer can color the glyph without
	// putting ANSI into Name, which the fuzzy filter matches raw.
	AgentState  string
	promptID    string
	promptOther bool
	promptMark  int8
	tour        int
	// AgentSeen is the unread bit behind a done AgentState: true once the
	// person has looked at the pane, which draws idle's mark (agentMark).
	AgentSeen bool
	// AgentSubagents is how many subagents the pane's agent is running, or
	// for a session the pane its state was rolled up from, which draws a
	// pane at rest as waiting.
	AgentSubagents int
	// Keybind marks a row that names one action, which enter runs and
	// PaletteRebindKey rebinds. Those rows are
	// reached only behind the "#" token and are hidden from every other query,
	// which is what keeps a few hundred of them out of a list of twenty
	// commands. See splitPaletteKeybinds.
	Keybind bool
	// Setting marks a row that opens the settings page on one row. There is
	// one per settings row, so they are left out of the empty palette and
	// ranked after every command, and a query that names a setting still
	// reaches it: "pane background" or "settings: pane background".
	Setting bool
	Action  func(m *OS) (*OS, tea.Cmd)
}

// GetCommandPaletteItems returns all available commands for the command palette.
func GetCommandPaletteItems() []CommandPaletteItem {
	return paletteCommands(nil)
}

type paletteCommand struct {
	Category, Bind, Name, Also, Shortcut string
}

var paletteWindowCommands = []paletteCommand{
	{Category: PaletteCategoryRun, Bind: "launcher", Name: "Run a program"},
	{Category: PaletteCategoryRun, Bind: "command_line", Name: "Run a tuios command", Also: "Command prompt"},

	{Category: "View", Bind: "start_screensaver", Name: "Start the screen saver"},
	{Category: "Window", Bind: "screenshot_window", Name: "Screenshot this window"},
	{Category: "Window", Bind: "screenshot", Name: "Screenshot a region", Shortcut: "drag to select"},
	{Category: "Window", Bind: "screenshot_screen", Name: "Screenshot the screen"},

	{Category: "View", Bind: "record_screen", Name: "Start or stop a screen recording", Also: "Record the screen"},
	{Category: "View", Bind: "record_mark", Name: "Mark this frame of the screen recording"},
	{Category: "Clipboard", Bind: "paste_image", Name: "Paste the clipboard image as a file path"},

	{Category: "Window", Bind: "new_window", Name: "New window", Also: "New pane"},
	{Category: "Window", Bind: "new_window_ssh", Name: "New window that runs the focused pane's ssh"},
	{Category: "Window", Bind: "new_window_on_host", Name: "New window on another machine"},
	{Category: "Window", Bind: "close_window", Name: "Close window", Also: "Close pane"},
	{Category: "Window", Bind: "prefix_rename_window", Name: "Rename window", Also: "Rename pane"},
	{Category: "Window", Bind: "prefix_fullscreen", Name: "Toggle zoom", Also: "Zoom pane"},
	{Category: "Window", Bind: "minimize_prefix_focused", Name: "Minimize window", Also: "Minimize pane"},
	{Category: "Window", Bind: "restore_all", Name: "Restore all minimized"},
	{Category: "Window", Bind: "minimize_prefix_focus_only", Name: "Focus only: minimize the other windows"},

	{Category: "Layout", Bind: "toggle_tiling", Name: "Toggle tiling"},
	{Category: "Layout", Bind: "split_horizontal", Name: "Split horizontal", Also: "Split pane horizontally"},
	{Category: "Layout", Bind: "split_ssh_horizontal", Name: "Split horizontal, and run the focused pane's ssh"},
	{Category: "Layout", Bind: "split_vertical", Name: "Split vertical", Also: "Split pane vertically"},
	{Category: "Layout", Bind: "split_ssh_vertical", Name: "Split vertical, and run the focused pane's ssh"},
	{Category: "Layout", Bind: "smart_split", Name: "Smart split", Also: "Split pane"},
	{Category: "Layout", Bind: "toggle_shared_borders", Name: "Toggle shared borders"},
	{Category: "Layout", Bind: "rotate_split", Name: "Rotate split"},
	{Category: "Layout", Bind: "equalize_splits", Name: "Equalize splits"},
	{Category: "Layout", Bind: "cycle_tiling_scheme", Name: "Cycle tiling scheme"},
	{Category: "Layout", Bind: "set_tiling_scheme_spiral", Name: "Set tiling scheme: spiral"},
	{Category: "Layout", Bind: "set_tiling_scheme_longest_side", Name: "Set tiling scheme: longest side"},
	{Category: "Layout", Bind: "set_tiling_scheme_alternate", Name: "Set tiling scheme: alternate"},
	{Category: "Layout", Bind: "set_tiling_scheme_smart_split", Name: "Set tiling scheme: smart split"},
	{Category: "Layout", Bind: "set_tiling_scheme_columns", Name: "Set tiling scheme: columns"},
	{Category: "Layout", Bind: "cycle_master_position", Name: "Cycle master position"},
}

var paletteLayoutCommands = []paletteCommand{
	{Category: "Layout", Bind: "add_master", Name: "Add a master pane"},
	{Category: "Layout", Bind: "remove_master", Name: "Remove a master pane"},
	{Category: "Layout", Bind: "swap_with_master", Name: "Swap with master pane"},
	{Category: "Layout", Bind: "focus_master", Name: "Focus master pane"},
	{Category: "Layout", Bind: "snap_fullscreen", Name: "Snap fullscreen"},
	{Category: "Layout", Bind: "layout_prefix_save", Name: "Save layout"},
	{Category: "Layout", Bind: "layout_prefix_load", Name: "Load layout"},

	{Category: "Navigation", Bind: "prefix_next_window", Name: "Next window", Also: "Next pane"},
	{Category: "Navigation", Bind: "prefix_prev_window", Name: "Previous window", Also: "Previous pane"},
	{Category: "Navigation", Bind: "last_pane", Name: "Go to the last window", Also: "Last pane"},
	{Category: "Navigation", Bind: "workspace_prefix_switch_1", Name: "Workspace 1"},
	{Category: "Navigation", Bind: "workspace_prefix_switch_2", Name: "Workspace 2"},
	{Category: "Navigation", Bind: "workspace_prefix_switch_3", Name: "Workspace 3"},
	{Category: "Navigation", Bind: "workspace_prefix_switch_4", Name: "Workspace 4"},
	{Category: "Navigation", Bind: "workspace_prefix_switch_5", Name: "Workspace 5"},
	{Category: "Navigation", Bind: "workspace_prefix_switch_6", Name: "Workspace 6"},
	{Category: "Navigation", Bind: "workspace_prefix_switch_7", Name: "Workspace 7"},
	{Category: "Navigation", Bind: "workspace_prefix_switch_8", Name: "Workspace 8"},
	{Category: "Navigation", Bind: "workspace_prefix_switch_9", Name: "Workspace 9"},
	{Category: "Navigation", Bind: "next_workspace", Name: "Next workspace"},
	{Category: "Navigation", Bind: "prev_workspace", Name: "Previous workspace"},

	{Category: "Layout", Bind: "next_saved_layout", Name: "Next layout"},
	{Category: "Layout", Bind: "prev_saved_layout", Name: "Previous layout"},

	{Category: "Window", Bind: "nest", Name: "Nest mode: send every key to the pane"},
	{Category: "Window", Bind: "toggle_multifocus_active", Name: "Toggle multifocus"},
	{Category: "Window", Bind: "toggle_multifocus_all", Name: "Toggle multifocus on all panes"},
	{Category: "Window", Bind: "close_workspace", Name: "Close workspace"},
	{Category: "Window", Bind: "workspace_prefix_rename", Name: "Rename workspace"},
	{Category: "Window", Bind: "clear_multifocus", Name: "Clear multifocus"},

	{Category: "Layout", Bind: "layout_bsp", Name: "Layout: BSP tiling"},
	{Category: "Layout", Bind: "layout_master_stack", Name: "Layout: master-stack"},
	{Category: "Layout", Bind: "layout_scrolling", Name: "Layout: scrolling (niri-style)"},
	{Category: "Layout", Bind: "layout_off", Name: "Layout: disable tiling"},
	{Category: "Layout", Bind: "scroll_cycle_width", Name: "Scroll: cycle column width"},
	{Category: "Layout", Bind: "scroll_maximize", Name: "Scroll: maximize column width"},
	{Category: "Layout", Bind: "scroll_consume", Name: "Scroll: move window into the column below"},
	{Category: "Layout", Bind: "scroll_expel", Name: "Scroll: move window out to its own column"},

	{Category: "Window", Bind: config.ActionEditScrollback, Name: "Edit the scrollback in the editor"},
	{Category: "Window", Bind: config.ActionClearScrollback, Name: "Clear the scrollback"},

	{Category: "Clipboard", Bind: config.ActionCopyLastOutput, Name: "Copy the last command output", Also: "Copy output"},
	{Category: "Window", Bind: config.ActionToggleTimeMarks, Name: "Time marks: show when commands and agent turns ran", Also: "Timestamps"},
	{Category: "Window", Bind: config.ActionTogglePaneLog, Name: "Pane log: write this pane to a file, or stop the log"},
	{Category: "Window", Bind: "window_prefix_float", Name: "Toggle floating"},

	{Category: "Navigation", Bind: "all_windows", Name: "All windows"},

	{Category: "Session", Bind: "new_session", Name: "New session"},
	{Category: "Session", Bind: "open_settings", Name: "Settings"},
	{Category: "Session", Bind: "prefix_agents_settings", Name: paletteAgentsSettingsName},
	{Category: "Session", Bind: "open_keybind_presets", Name: "Keybind preset"},
	{Category: "Session", Bind: "use_simple_controls", Name: "Use simple controls"},
	{Category: "Session", Bind: "use_keyboard_controls", Name: "Use keyboard controls"},
	{Category: "Session", Bind: "theme_picker", Name: "Theme picker"},
	{Category: "Session", Bind: "look_picker", Name: "Choose a look"},
	{Category: "Session", Bind: "share_look", Name: "Share my look"},
	{Category: "Session", Bind: "edit_theme", Name: "Edit theme"},

	{Category: PaletteCategoryKeybind, Bind: "prefix_keybinds", Name: "Keybind manager", Also: "shortcuts"},
	{Category: PaletteCategoryKeybind, Bind: "prefix_keybinds", Name: "Rebind a key", Shortcut: "or type #close"},
	{Category: PaletteCategoryKeybind, Bind: "prefix_keybinds", Name: "Unbind a key", Shortcut: "or type #close"},

	{Category: "Session", Bind: "restart_daemon", Name: paletteRestartDaemonName, Shortcut: "stops programs"},
	{Category: "Session", Bind: "reload_config", Name: "Reload config"},
	{Category: "Session", Bind: "prefix_toggle_sidebar", Name: "Toggle sidebar"},
	{Category: "Session", Bind: "toggle_focus_follows_mouse", Name: "Toggle focus follows mouse"},
	{Category: "Session", Bind: "prefix_session_switcher", Name: "Switch session"},
	{Category: "Session", Bind: "prefix_new_task", Name: "New task"},
	{Category: "Session", Bind: "add_machine", Name: "Add a machine", Also: "Add a host ssh remote"},
}

var paletteMachineCommands = []paletteCommand{
	{Category: "Session", Bind: "ports_picker", Name: "Ports", Also: "Port forwards"},
	{Category: "Session", Bind: "slow_commands", Name: "Slow commands", Also: "long running shell command finished"},
	{Category: "Session", Bind: "next_host", Name: "Next machine"},
	{Category: "Session", Bind: "prev_host", Name: "Previous machine"},
	{Category: "Session", Bind: "host_connect", Name: "Connect a machine", Also: "host ssh remote reattach"},
	{Category: "Session", Bind: "host_disconnect", Name: "Disconnect a machine", Also: "Detach a host ssh remote"},
	{Category: "Session", Bind: "host_mute", Name: "Mute a machine in the Inbox"},
	{Category: "Session", Bind: "host_unmute", Name: "Unmute a machine in the Inbox"},

	{Category: paletteCategoryAgents, Bind: "open_mailbox", Name: "Agents: open mailbox"},
	{Category: paletteCategoryAgents, Bind: "prefix_inbox", Name: "Agents: what needs you"},
	{Category: paletteCategoryAgents, Bind: "new_agent", Name: "Agents: start an agent"},
	{Category: paletteCategoryAgents, Bind: "dispatch_pause", Name: "Agents: pause all task dispatch"},
	{Category: paletteCategoryAgents, Bind: "dispatch_resume", Name: "Agents: start task dispatch again"},

	{Category: "Files", Bind: "prefix_transfers", Name: "Copies between machines"},

	{Category: paletteCategoryAgents, Bind: "prefix_next_attention", Name: "Agents: go to the oldest waiting"},
	{Category: paletteCategoryAgents, Bind: "next_agent", Name: "Agents: next agent"},
	{Category: paletteCategoryAgents, Bind: "prev_agent", Name: "Agents: previous agent"},
	{Category: paletteCategoryAgents, Bind: "prefix_review", Name: paletteReviewName},
	{Category: paletteCategoryAgents, Bind: "prefix_mail", Name: "Agents: mail for you"},

	{Category: "Session", Bind: "toggle_help", Name: "Show help"},
}

var paletteSessionCommands = []paletteCommand{
	{Category: "Session", Bind: "release_notes", Name: "Show the release notes"},
	{Category: "Session", Bind: "debug_prefix_logs", Name: "Show logs"},
	{Category: "Session", Bind: "prefix_scrollback", Name: "Toggle scrollback browser"},
	{Category: "Session", Bind: "choose_tree", Name: "Panes: find a pane in every session"},
	{Category: "Session", Bind: "goto_picker", Name: "Go to: an agent, session, workspace or pane"},
	{Category: "Session", Bind: "set_note", Name: "Session note: what this session is for or what comes next"},
	{Category: "Session", Bind: "new_worktree", Name: "New worktree: a branch and a session in this pane's repository"},
	{Category: "Session", Bind: "hints", Name: "Hints: label text on the pane to copy it"},

	{Category: "View", Bind: "toggle_calm", Name: "Calm mode: stop motion and quiet messages"},
	{Category: "Session", Bind: "toggle_keep_awake", Name: "Keep this computer awake: on while a pane is busy, or off"},
	{Category: "Session", Bind: "toggle_scratch", Name: "Scratch: show or hide the scratch terminal"},
	{Category: "Session", Bind: "pick_path", Name: "Path: pick a file or folder and type its path"},
	{Category: "Session", Bind: "display_panes", Name: "Panes: label the panes and focus one"},
	{Category: "Session", Bind: "hints_all_panes", Name: "Hints: label text on all panes to copy it"},
	{Category: "Session", Bind: "open_path_here", Name: "Path: open a path here, a far one as a read-only copy"},
	{Category: "Session", Bind: "debug_prefix_showkeys", Name: "Toggle show keys"},
	{Category: "Session", Bind: "toggle_pip", Name: "Picture in picture: pin or unpin the focused pane"},
	{Category: "Session", Bind: "toggle_spotlight", Name: "Toggle spotlight"},
	{Category: "Session", Bind: "debug_prefix_animations", Name: "Toggle animations"},
	{Category: "Session", Bind: "prefix_exit_mode", Name: "Window management mode"},
	{Category: "Session", Bind: "tape_prefix_review", Name: "Tape: review the project tape"},
	{Category: "Session", Bind: "toggle_tape_manager", Name: "Open the tape manager"},
	{Category: "Session", Bind: "prefix_selection", Name: "Enter copy mode"},
	{Category: "Session", Bind: "copy_mode_search_forward", Name: "Copy mode: search forward"},
	{Category: "Session", Bind: "copy_mode_search_backward", Name: "Copy mode: search backward"},
	{Category: "Session", Bind: "multi_copy_mode", Name: paletteMultiCopyName},
}

func paletteCommands(reg *config.KeybindRegistry) []CommandPaletteItem {
	const workspaces = 9
	count := len(paletteWindowCommands) + len(config.MasterPositions) + len(paletteLayoutCommands) +
		len(paletteMachineCommands) + len(paletteSessionCommands) + 2 + workspaces
	items := slices.Grow([]CommandPaletteItem{}, count)
	add := func(commands []paletteCommand) {
		for i := range commands {
			c := &commands[i]
			items = append(items, CommandPaletteItem{
				Category: c.Category, Bind: c.Bind, Name: c.Name, Also: c.Also, Shortcut: c.Shortcut,
			})
		}
	}
	add(paletteWindowCommands)
	for _, pos := range config.MasterPositions {
		items = append(items, CommandPaletteItem{
			Name:     "Set master position: " + pos,
			Bind:     "set_master_position_" + pos,
			Category: "Layout",
		})
	}
	add(paletteLayoutCommands)
	items = append(items, CommandPaletteItem{
		Category: "Files", Name: "Open result log",
		Action: func(m *OS) (*OS, tea.Cmd) { return m, m.openResultLog() },
	})
	items = append(items, CommandPaletteItem{
		Category: "Files", Name: "Find locations from a command", Also: "locate grep errors file line",
		Action: func(m *OS) (*OS, tea.Cmd) {
			m.OpenLocateAsk()
			return m, nil
		},
	})
	add(paletteMachineCommands)
	items = append(items, CommandPaletteItem{
		Category: "Session", Name: "Search the help", Also: "how do I, question, docs, guide",
		Action: func(m *OS) (*OS, tea.Cmd) {
			return m, m.OpenHelpSearch()
		},
	})
	add(paletteSessionCommands)
	for n := 1; n <= workspaces; n++ {
		ws := strconv.Itoa(n)
		items = append(items, CommandPaletteItem{
			Name:     "Move window to workspace " + ws,
			Also:     "Move pane to workspace " + ws,
			Bind:     "move_and_follow_" + ws,
			Category: "Window",
		})
	}
	if reg == nil {
		reg = config.DefaultKeybindRegistry()
	}
	presses := config.PressesByAction(reg)
	leaderPrefix := cmp.Or(reg.GetConfig().Keybindings.LeaderKey, config.DefaultLeaderKey) + " "
	for i := range items {
		it := &items[i]
		if keys := presses[it.Bind]; it.Bind != "" && it.Shortcut == "" && len(keys) > 0 {
			if rest, ok := strings.CutPrefix(keys[0], leaderPrefix); ok {
				it.Shortcut = "prefix+" + rest
			} else {
				it.Shortcut = keys[0]
			}
		}
	}
	return items
}

var paletteStateTokens = []struct {
	name   string
	states []string
}{
	{"attention", []string{"needs_input", "errored"}},
	{"working", []string{"working"}},
	{"needs_input", []string{"needs_input"}},
	{"done", []string{"done"}},
	{"idle", []string{"idle"}},
	{"errored", []string{"errored"}},
	{"limit_reached", []string{"limit_reached"}},
}

func splitPaletteQuery(query string) (states []string, filtered bool, rest string) {
	tok, after, _ := strings.Cut(strings.TrimSpace(query), " ")
	if !strings.HasPrefix(tok, "@") {
		return nil, false, query
	}
	rest = strings.TrimSpace(after)
	name := strings.ToLower(tok[1:])
	if name == "" {
		return nil, true, rest
	}
	for _, t := range paletteStateTokens {
		if strings.HasPrefix(t.name, name) {
			return t.states, true, rest
		}
	}
	return []string{}, true, rest
}

func paletteStateMatches(item CommandPaletteItem, states []string) bool {
	if item.AgentState == "" {
		return false
	}
	if states == nil {
		return true
	}
	return slices.Contains(states, item.AgentState)
}

// FilterCommandPalette filters command palette items by a query string, best
// match first, after an optional leading "@state" token narrows the list to the
// panes in that state (see splitPaletteQuery).
//
// Matching is the shared scored matcher, so one box ranks static commands and
// panes against each other. Name is matched on its own and Category is a weaker
// fallback, so a row admitted only by its section name can never outrank one
// that matched what it actually says.
func FilterCommandPalette(items []CommandPaletteItem, query string) []CommandPaletteItem {
	if paletteGrouped(query) {
		return groupPaletteItems(items)
	}
	keybinds, keybindRest := splitPaletteKeybinds(query)
	states, filtered, rest := splitPaletteQuery(query)
	commands := make([]CommandPaletteItem, 0, len(items))
	var settings []CommandPaletteItem
	for i := range items {
		it := &items[i]
		if it.Keybind != keybinds || (!keybinds && filtered && !paletteStateMatches(*it, states)) {
			continue
		}
		if it.Setting && !filtered && !keybinds {
			settings = append(settings, *it)
		} else {
			commands = append(commands, *it)
		}
	}
	if keybinds {
		return matchPaletteItems(commands, keybindRest)
	}
	if filtered {
		return matchPaletteItems(commands, rest)
	}
	out := matchPaletteItems(commands, query)
	if strings.TrimSpace(query) == "" || len(settings) == 0 {
		return toursLast(out, query)
	}
	var m fuzzy.Matcher
	for _, h := range m.FilterIndex(query, len(settings), func(i int) string { return paletteSettingPrefix + settings[i].Name }) {
		item := settings[h.Index]
		item.Match = nil
		for _, p := range h.Positions {
			if p >= len(paletteSettingPrefix) {
				item.Match = append(item.Match, p-len(paletteSettingPrefix))
			}
		}
		out = append(out, item)
	}
	return toursLast(out, query)
}

func toursLast(out []CommandPaletteItem, query string) []CommandPaletteItem {
	word, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(query)), " ")
	if len(word) < 3 || !strings.Contains(strings.ToLower(tourPalettePrefix+tourPaletteWords+"advanced"), word) {
		slices.SortStableFunc(out, func(a, b CommandPaletteItem) int { return min(a.tour, 1) - min(b.tour, 1) })
	}
	return out
}

func paletteGrouped(query string) bool { return query == "" }

func groupPaletteItems(items []CommandPaletteItem) []CommandPaletteItem {
	groups := map[string][]int{}
	var order []string
	for i := range items {
		it := &items[i]
		if it.Setting || it.Keybind {
			continue
		}
		if groups[it.Category] == nil {
			order = append(order, it.Category)
		}
		groups[it.Category] = append(groups[it.Category], i)
	}
	out := make([]CommandPaletteItem, 0, len(items))
	for _, category := range order {
		for _, i := range groups[category] {
			out = append(out, items[i])
		}
	}
	return out
}

const paletteSettingPrefix = "Settings: "

func matchPaletteItems(items []CommandPaletteItem, query string) []CommandPaletteItem {
	if query == "" {
		return items
	}
	var m fuzzy.Matcher
	n := len(items)
	hits := m.FilterIndex(query, 2*n, func(i int) string {
		if i < n {
			return printableTitle(items[i].Name)
		}
		return items[i-n].Also
	})

	named := make([]bool, n)
	out := make([]CommandPaletteItem, 0, n)
	for _, h := range hits {
		i := h.Index % n
		if named[i] {
			continue
		}
		named[i] = true
		item := items[i]
		item.Match = nil
		if h.Index < n {
			item.Match = h.Positions
		}
		out = append(out, item)
	}
	if fuzzy.Match(query, tourPalettePrefix+tourPaletteWords) {
		tourPaletteOrder(out)
	}

	for i, item := range items {
		if named[i] || item.Category == "" || !fuzzy.Match(query, item.Category) {
			continue
		}
		item.Match = nil
		out = append(out, item)
	}
	return out
}
