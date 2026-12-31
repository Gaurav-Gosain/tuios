package config

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// MenuState is what a which-key menu's rows depend on besides the keymap.
type MenuState struct {
	// Daemon swaps the leader menu's detach and quit rows: in a daemon
	// session d detaches and q opens the quit menu.
	Daemon bool
	// MultiCopy is the number of panes multi copy mode would take, zero when
	// it is off. The copy-mode row says so when it is on.
	MultiCopy int
	// Spotlight is set while the spotlight is on, and the sidebar row then
	// says the key turns it off.
	Spotlight bool
	// Minimized is the number of minimized windows the restore row counts,
	// or -1 to leave the count out.
	Minimized int
	// Handles reports whether the client runs an action. A row keeps only
	// the keys of the actions that it runs. Nil runs every action.
	Handles func(action string) bool
}

type menuPart struct{ action, desc string }

type menuRow struct {
	parts    []menuPart
	desc     string
	numbered bool
	submenu  bool
}

func row(action, desc string) menuRow {
	return menuRow{parts: []menuPart{{action, desc}}, desc: desc}
}

func pair(desc string, parts ...menuPart) menuRow { return menuRow{parts: parts, desc: desc} }

func part(action, desc string) menuPart { return menuPart{action, desc} }

type menuSection struct {
	title string
	rows  []menuRow
}

var workspaceMenuRows = []menuRow{
	{parts: []menuPart{{"workspace_prefix_switch_1", "Switch to workspace"}, {"workspace_prefix_switch_2", "Switch to workspace"}, {"workspace_prefix_switch_3", "Switch to workspace"}, {"workspace_prefix_switch_4", "Switch to workspace"}, {"workspace_prefix_switch_5", "Switch to workspace"}, {"workspace_prefix_switch_6", "Switch to workspace"}, {"workspace_prefix_switch_7", "Switch to workspace"}, {"workspace_prefix_switch_8", "Switch to workspace"}, {"workspace_prefix_switch_9", "Switch to workspace"}}, desc: "Switch to workspace", numbered: true},
	{parts: []menuPart{{"workspace_prefix_move_1", "Move window to workspace"}, {"workspace_prefix_move_2", "Move window to workspace"}, {"workspace_prefix_move_3", "Move window to workspace"}, {"workspace_prefix_move_4", "Move window to workspace"}, {"workspace_prefix_move_5", "Move window to workspace"}, {"workspace_prefix_move_6", "Move window to workspace"}, {"workspace_prefix_move_7", "Move window to workspace"}, {"workspace_prefix_move_8", "Move window to workspace"}, {"workspace_prefix_move_9", "Move window to workspace"}}, desc: "Move window to workspace", numbered: true},
	{parts: []menuPart{{"workspace_prefix_rename", "Rename workspace"}}, desc: "Rename workspace"},
	{parts: []menuPart{{"new_workspace", "New workspace"}}, desc: "New workspace"},
	{parts: []menuPart{{"close_workspace", "Close workspace"}}, desc: "Close workspace"},
	{parts: []menuPart{{"prev_workspace", "Previous workspace"}, {"next_workspace", "Next workspace"}}, desc: "Prev/next workspace"},
	{parts: []menuPart{{"last_workspace", "Last workspace"}}, desc: "Last workspace"},
	{parts: []menuPart{{"prefix_cancel", "Cancel"}}, desc: "Cancel"},
}

var minimizeMenuRows = []menuRow{
	{parts: []menuPart{{"minimize_prefix_focused", "Minimize window"}}, desc: "Minimize window"},
	{parts: []menuPart{{"minimize_prefix_restore_1", "Restore window"}, {"minimize_prefix_restore_2", "Restore window"}, {"minimize_prefix_restore_3", "Restore window"}, {"minimize_prefix_restore_4", "Restore window"}, {"minimize_prefix_restore_5", "Restore window"}, {"minimize_prefix_restore_6", "Restore window"}, {"minimize_prefix_restore_7", "Restore window"}, {"minimize_prefix_restore_8", "Restore window"}, {"minimize_prefix_restore_9", "Restore window"}}, desc: "Restore window", numbered: true},
	{parts: []menuPart{{"restore_all", "Restore all"}}, desc: "Restore all"},
	{parts: []menuPart{{"minimize_prefix_focus_only", "Focus only"}}, desc: "Focus only"},
	{parts: []menuPart{{"prefix_cancel", "Cancel"}}, desc: "Cancel"},
}

var windowMenuRows = []menuRow{
	{parts: []menuPart{{"new_window", "New window"}}, desc: "New window"},
	{parts: []menuPart{{"close_window", "Close window"}}, desc: "Close window"},
	{parts: []menuPart{{"window_prefix_rename", "Rename window"}}, desc: "Rename window"},
	{parts: []menuPart{{"prefix_next_window", "Next window"}}, desc: "Next window"},
	{parts: []menuPart{{"prefix_prev_window", "Previous window"}}, desc: "Previous window"},
	{parts: []menuPart{{"toggle_tiling", "Toggle tiling"}}, desc: "Toggle tiling"},
	{parts: []menuPart{{"window_prefix_float", "Toggle floating"}}, desc: "Toggle floating"},
	{parts: []menuPart{{"split_vertical", "Split right"}}, desc: "Split right"},
	{parts: []menuPart{{"split_horizontal", "Split down"}}, desc: "Split down"},
	{parts: []menuPart{{"prefix_fullscreen", "Toggle zoom"}}, desc: "Toggle zoom"},
	{parts: []menuPart{{ActionTogglePaneLog, "Pane log"}}, desc: "Pane log"},
	{parts: []menuPart{{ActionToggleTimeMarks, "Time marks"}}, desc: "Time marks"},
	{parts: []menuPart{{"ports_picker", "Ports"}}, desc: "Ports"},
	{parts: []menuPart{{"slow_commands", "Slow commands"}}, desc: "Slow commands"},
	{parts: []menuPart{{"terminal_focus_left", "Focus pane left"}, {"focus_down", "Focus pane down"}, {"focus_up", "Focus pane up"}, {"terminal_focus_right", "Focus pane right"}}, desc: "Focus pane"},
	{parts: []menuPart{{"swap_left", "Swap pane left"}, {"swap_down", "Swap pane down"}, {"swap_up", "Swap pane up"}, {"swap_right", "Swap pane right"}}, desc: "Swap pane"},
	{parts: []menuPart{{"resize_master_shrink", "Narrower"}, {"resize_master_grow", "Wider"}}, desc: "Pane width"},
	{parts: []menuPart{{"resize_height_shrink", "Shorter"}, {"resize_height_grow", "Taller"}}, desc: "Pane height"},
	{parts: []menuPart{{"prefix_cancel", "Cancel"}}, desc: "Cancel"},
}

var debugMenuRows = []menuRow{
	{parts: []menuPart{{"debug_prefix_logs", "Show logs"}}, desc: "Show logs"},
	{parts: []menuPart{{"debug_prefix_cache", "Toggle cache statistics"}}, desc: "Toggle cache statistics"},
	{parts: []menuPart{{"debug_prefix_showkeys", "Toggle show keys"}}, desc: "Toggle show keys"},
	{parts: []menuPart{{"debug_prefix_animations", "Toggle animations"}}, desc: "Toggle animations"},
	{parts: []menuPart{{"prefix_cancel", "Cancel"}}, desc: "Cancel"},
}

var tapeMenuRows = []menuRow{
	{parts: []menuPart{{"toggle_tape_manager", "Open the tape manager"}}, desc: "Open the tape manager"},
	{parts: []menuPart{{"tape_prefix_review", "Review project tape"}}, desc: "Review project tape"},
	{parts: []menuPart{{"tape_prefix_record", "Start recording"}}, desc: "Start recording"},
	{parts: []menuPart{{"tape_prefix_stop", "Stop recording"}}, desc: "Stop recording"},
	{parts: []menuPart{{"record_screen", "Record the screen"}}, desc: "Record the screen"},
	{parts: []menuPart{{"record_mark", "Mark the screen recording"}}, desc: "Mark the screen recording"},
	{parts: []menuPart{{"prefix_cancel", "Cancel"}}, desc: "Cancel"},
}

var layoutMenuRows = []menuRow{
	{parts: []menuPart{{"layout_prefix_load", "Load layout"}}, desc: "Load layout"},
	{parts: []menuPart{{"layout_prefix_save", "Save layout"}}, desc: "Save layout"},
	{parts: []menuPart{{"snap_corner_1", "Snap window to a corner"}, {"snap_corner_2", "Snap window to a corner"}, {"snap_corner_3", "Snap window to a corner"}, {"snap_corner_4", "Snap window to a corner"}}, desc: "Snap window to a corner", numbered: true},
	{parts: []menuPart{{"resize_width_50", "Resize focused window width (%)"}, {"resize_width_60", "Resize focused window width (%)"}, {"resize_width_70", "Resize focused window width (%)"}, {"resize_width_80", "Resize focused window width (%)"}, {"resize_width_90", "Resize focused window width (%)"}}, desc: "Resize focused window width (%)", numbered: true},
	{parts: []menuPart{{"resize_height_50", "Resize focused window height (%)"}, {"resize_height_60", "Resize focused window height (%)"}, {"resize_height_70", "Resize focused window height (%)"}, {"resize_height_80", "Resize focused window height (%)"}, {"resize_height_90", "Resize focused window height (%)"}}, desc: "Resize focused window height (%)", numbered: true},
	{parts: []menuPart{{"cycle_master_position", "Cycle master position"}}, desc: "Cycle master position"},
	{parts: []menuPart{{"swap_with_master", "Swap with master pane"}}, desc: "Swap with master pane"},
	{parts: []menuPart{{"focus_master", "Focus master pane"}}, desc: "Focus master pane"},
	{parts: []menuPart{{"add_master", "Add a master pane"}, {"remove_master", "Remove a master pane"}}, desc: "Add/remove a master pane"},
	{parts: []menuPart{{"prefix_cancel", "Cancel"}}, desc: "Cancel"},
}

var leaderWorkspaceRows = []menuRow{
	{parts: []menuPart{{"new_workspace", "New workspace"}}, desc: "New workspace"},
	{parts: []menuPart{{"next_workspace", "Next workspace"}, {"prev_workspace", "Previous workspace"}}, desc: "Next/prev workspace"},
	{parts: []menuPart{{"last_workspace", "Last workspace"}}, desc: "Last workspace"},
	{parts: []menuPart{{"switch_workspace_1", "Go to workspace"}, {"switch_workspace_2", "Go to workspace"}, {"switch_workspace_3", "Go to workspace"}, {"switch_workspace_4", "Go to workspace"}, {"switch_workspace_5", "Go to workspace"}, {"switch_workspace_6", "Go to workspace"}, {"switch_workspace_7", "Go to workspace"}, {"switch_workspace_8", "Go to workspace"}, {"switch_workspace_9", "Go to workspace"}}, desc: "Go to workspace", numbered: true},
	{parts: []menuPart{{"rename_workspace", "Rename workspace"}}, desc: "Rename workspace"},
	{parts: []menuPart{{"close_workspace", "Close workspace"}}, desc: "Close workspace"},
	{parts: []menuPart{{"break_pane", "Pane to a new workspace"}}, desc: "Pane to a new workspace"},
}

var leaderWindowRows = []menuRow{
	{parts: []menuPart{{"new_window", "New window"}}, desc: "New window"},
	{parts: []menuPart{{"close_window", "Close window"}}, desc: "Close window"},
	{parts: []menuPart{{"prefix_rename_window", "Rename window"}}, desc: "Rename window"},
	{parts: []menuPart{{"prefix_next_window", "Next window"}, {"prefix_prev_window", "Previous window"}}, desc: "Next/prev window"},
	{parts: []menuPart{{"prefix_select_0", "Jump to window"}, {"prefix_select_1", "Jump to window"}, {"prefix_select_2", "Jump to window"}, {"prefix_select_3", "Jump to window"}, {"prefix_select_4", "Jump to window"}, {"prefix_select_5", "Jump to window"}, {"prefix_select_6", "Jump to window"}, {"prefix_select_7", "Jump to window"}, {"prefix_select_8", "Jump to window"}, {"prefix_select_9", "Jump to window"}}, desc: "Jump to window", numbered: true},
	{parts: []menuPart{{"prefix_fullscreen", "Toggle zoom"}}, desc: "Toggle zoom"},
	{parts: []menuPart{{"minimize_window", "Minimize window"}}, desc: "Minimize window"},
}

var leaderPaneRows = []menuRow{
	{parts: []menuPart{{"terminal_focus_left", "Focus pane left"}, {"focus_up", "Focus pane up"}, {"focus_down", "Focus pane down"}, {"terminal_focus_right", "Focus pane right"}}, desc: "Focus pane"},
	{parts: []menuPart{{"prefix_toggle_tiling", "Toggle tiling"}}, desc: "Toggle tiling"},
	{parts: []menuPart{{"split_horizontal", "Split down"}}, desc: "Split down"},
	{parts: []menuPart{{"split_vertical", "Split right"}}, desc: "Split right"},
	{parts: []menuPart{{"rotate_split", "Rotate split"}}, desc: "Rotate split"},
	{parts: []menuPart{{"equalize_splits", "Equalize splits"}}, desc: "Equalize splits"},
	{parts: []menuPart{{"hints", "Hints"}, {"display_panes", "Pane labels"}, {"pick_path", "Pick a path"}}, desc: "Hints, labels, paths"},
	{parts: []menuPart{{"last_pane", "Last window"}}, desc: "Last window"},
	{parts: []menuPart{{"mark_pane", "Mark pane"}}, desc: "Mark pane"},
	{parts: []menuPart{{"resize_pane_left_5", "Resize pane left"}, {"resize_pane_up_5", "Resize pane up"}, {"resize_pane_down_5", "Resize pane down"}, {"resize_pane_right_5", "Resize pane right"}}, desc: "Resize pane"},
	{parts: []menuPart{{"cycle_layout", "Next layout"}}, desc: "Next layout"},
}

var leaderSessionRows = []menuRow{
	{parts: []menuPart{{"prev_session", "Previous session"}, {"next_session", "Next session"}}, desc: "Prev/next session"},
	{parts: []menuPart{{"prefix_session_switcher", "Sessions"}, {"new_worktree", "New worktree"}}, desc: "Sessions/new worktree"},
	{parts: []menuPart{{"prefix_workspace_switcher", "Workspaces"}, {"set_note", "Session note"}}, desc: "Workspaces/session note"},
	{parts: []menuPart{{"choose_tree", "Find a pane"}}, desc: "Find a pane"},
	{parts: []menuPart{{"goto_picker", "Go to anything"}, {"prefix_new_task", "New task"}}, desc: "Go to anything/new task"},
	{parts: []menuPart{{"prefix_close_session", "Kill session"}}, desc: "Kill session"},
	{parts: []menuPart{{"toggle_scratch", "Scratch terminal"}}, desc: "Scratch terminal"},
	{parts: []menuPart{{"last_session", "Last session"}}, desc: "Last session"},
	{parts: []menuPart{{"rename_session", "Rename session"}}, desc: "Rename session"},
}

var leaderMenuRows = []menuRow{
	{parts: []menuPart{{"prefix_tuios", "tuios"}}, desc: "tuios", submenu: true},
	{parts: []menuPart{{"prefix_workspace", "Workspace"}}, desc: "Workspace", submenu: true},
	{parts: []menuPart{{"prefix_minimize", "Minimize"}}, desc: "Minimize", submenu: true},
	{parts: []menuPart{{"prefix_window", "Window"}}, desc: "Window", submenu: true},
	{parts: []menuPart{{"prefix_layout", "Layout"}}, desc: "Layout", submenu: true},
	{parts: []menuPart{{"prefix_tape", "Tape"}}, desc: "Tape", submenu: true},
	{parts: []menuPart{{"prefix_debug", "Debug"}}, desc: "Debug", submenu: true},
}

var leaderToolRows = []menuRow{
	{parts: []menuPart{{"command_palette", "Command palette"}}, desc: "Command palette"},
	{parts: []menuPart{{"command_line", "Run a tuios command"}}, desc: "Run a tuios command"},
	{parts: []menuPart{{"reload_config", "Reload config"}}, desc: "Reload config"},
	{parts: []menuPart{{"send_prefix", "Send the leader"}}, desc: "Send the leader"},
	{parts: []menuPart{{"launcher", "Run a program"}}, desc: "Run a program"},
	{parts: []menuPart{{"open_settings", "Settings"}}, desc: "Settings"},
	{parts: []menuPart{{"prefix_keybinds", "Keybind manager"}}, desc: "Keybind manager"},
	{parts: []menuPart{{"prefix_screenshot", "Screenshot"}}, desc: "Screenshot"},
	{parts: []menuPart{{ActionCopyLastOutput, "Copy last output"}}, desc: "Copy last output"},
	{parts: []menuPart{{"prefix_transfers", "Copies"}}, desc: "Copies"},
	{parts: []menuPart{{"prefix_jump_notif", "Newest message"}}, desc: "Newest message"},
	{parts: []menuPart{{"prefix_last_message", "Show last message"}}, desc: "Show last message"},
	{parts: []menuPart{{"toggle_help", "Help"}}, desc: "Help"},
}

var leaderAgentRows = []menuRow{
	{parts: []menuPart{{"prefix_inbox", "Agents view"}}, desc: "Agents view"},
	{parts: []menuPart{{"prefix_next_attention", "Oldest waiting"}}, desc: "Oldest waiting"},
	{parts: []menuPart{{"prev_agent", "Previous agent"}, {"next_agent", "Next agent"}}, desc: "Prev/next agent"},
	{parts: []menuPart{{"prefix_mail", "Mail for you"}}, desc: "Mail for you"},
	{parts: []menuPart{{"prefix_next_finished", "Newest finished"}}, desc: "Newest finished"},
	{parts: []menuPart{{"prefix_review", "Review changes"}}, desc: "Review changes"},
	{parts: []menuPart{{"prefix_agents_settings", "Agents settings"}}, desc: "Agents settings"},
}

func menuSections(prefixType string, st MenuState) []menuSection {
	one := func(rows []menuRow) []menuSection { return []menuSection{{rows: rows}} }
	switch prefixType {
	case "workspace":
		return one(workspaceMenuRows)
	case "minimize":
		rows := minimizeMenuRows
		if st.Minimized >= 0 {
			rows = slices.Clone(rows)
			r := rows[1]
			r.desc = fmt.Sprintf("Restore window (%d minimized)", st.Minimized)
			r.parts = slices.Clone(r.parts)
			for i := range r.parts {
				r.parts[i].desc = r.desc
			}
			rows[1] = r
		}
		return one(rows)
	case "window":
		return one(windowMenuRows)
	case "debug":
		return one(debugMenuRows)
	case "tape":
		return one(tapeMenuRows)
	case "layout":
		return one(layoutMenuRows)
	}

	sessions := menuSection{title: "Sessions", rows: slices.Clip(leaderSessionRows)}
	modes := menuSection{title: "Modes"}
	if st.Daemon {
		sessions.rows = append(sessions.rows, row("prefix_detach", "Detach session"), row("prefix_quit", "Quit menu"))
		modes.rows = append(modes.rows, pair("Window/nest mode", part("prefix_exit_mode", "Window mode"), part("nest", "Nest mode")))
	} else {
		sessions.rows = append(sessions.rows, row("prefix_quit", "Quit application"))
		modes.rows = append(modes.rows, pair("Window/nest mode", part("prefix_detach", "Window mode"), part("prefix_exit_mode", "Window mode"), part("nest", "Nest mode")))
	}
	copyRow := pair("Copy/paste image/buffer", part("prefix_selection", "Copy mode"), part("paste_image", "Paste image"), part("paste_buffer", "Paste buffer"))
	if st.MultiCopy > 0 {
		copyRow.desc = fmt.Sprintf("Multi copy (%d)/paste image/buffer", st.MultiCopy)
		copyRow.parts[0].desc = fmt.Sprintf("Multi copy (%d)", st.MultiCopy)
	}
	sidebarRow := pair("Sidebar/other/spotlight", part("prefix_toggle_sidebar", "Sidebar"), part("prefix_toggle_other_rail", "Other rail"), part("toggle_spotlight", "Spotlight"))
	if st.Spotlight {
		sidebarRow.desc = "Sidebar/other/spotlight off"
		sidebarRow.parts[2].desc = "Spotlight off"
	}
	modes.rows = append(modes.rows,
		copyRow,
		pair("Calm/privacy", part("toggle_calm", "Calm mode"), part("toggle_privacy", "Privacy mode")),
		pair("Scrollback/editor/buffers", part("prefix_scrollback", "Scrollback browser"), part(ActionEditScrollback, "Scrollback in editor"), part("choose_buffer", "Paste buffers")),
		sidebarRow,
		row("prefix_explore", "Focus sidebar"),
		row("prefix_file_search", "Files"),
	)
	return []menuSection{
		{title: "Workspaces", rows: leaderWorkspaceRows},
		{title: "Windows", rows: leaderWindowRows},
		{title: "Panes", rows: leaderPaneRows},
		sessions,
		modes,
		{title: "Menus", rows: leaderMenuRows},
		{title: "Tools", rows: leaderToolRows},
		{title: "Agents", rows: leaderAgentRows},
	}
}

// IsAgentPrefixKeybinding reports whether a prefix menu line is one that only
// means something to a person running agents: the Inbox, the oldest waiting
// item, the Inbox on its mail, reviewing a pane's changes, the newest finished
// turn, the Agents settings tab and stepping between agent panes. The client leaves them out of the menu
// until an agent has been seen; the keys work either way.
func IsAgentPrefixKeybinding(k Keybinding) bool {
	switch k.Action {
	case "prefix_inbox", "prefix_next_attention", "prefix_mail", "prefix_review", "prefix_next_finished", "prefix_agents_settings",
		"next_agent", "prev_agent":
		return true
	}
	return false
}

// IsTransfersPrefixKeybinding reports whether a prefix menu line is the one
// that opens the Copies panel. The client leaves it out while no copy exists,
// as it draws nothing else for copies then; the key works either way. An
// 80x24 screen has no row to spare for it.
func IsTransfersPrefixKeybinding(k Keybinding) bool {
	return k.Action == "prefix_transfers"
}

// IsAgentsSettingsPrefixKeybinding reports whether a prefix menu line is the
// one that opens the settings page's Agents tab. The client leaves it out
// where it has no such tab, such as over SSH.
func IsAgentsSettingsPrefixKeybinding(k Keybinding) bool {
	return k.Action == "prefix_agents_settings"
}

var prefixMenuScopes = map[string]string{
	"":          ScopePrefix,
	"window":    ScopePrefixWindow,
	"minimize":  ScopePrefixMinimize,
	"workspace": ScopePrefixWorkspce,
	"debug":     ScopePrefixDebug,
	"tape":      ScopePrefixTape,
	"layout":    ScopePrefixLayout,
	"tuios":     ScopePrefixTuios,
}

// PrefixMenuGroups returns a which-key menu's lines, in the sections the panel
// draws them under, with the keys the registry has bound. prefixType is ""
// for the leader's menu, or the name of a sub-prefix: workspace, minimize,
// window, debug, tape or layout.
//
// A row whose action has no live key is left out: an unbound key, or one
// another action shadows, does nothing, and a menu that offers it is wrong.
// A key bound in the prefix to an action the menu has no row for, such as a
// command entry, gets a row of its own at the end.
//
// A nil registry reads the shipped keymap.
func PrefixMenuGroups(r *KeybindRegistry, prefixType string, st MenuState) []KeybindingGroup {
	if r == nil {
		r = defaultMenuRegistry()
	}
	live := r.liveScope(prefixMenuScopes[prefixType])

	listed := map[string]bool{}
	var groups []KeybindingGroup
	for _, sec := range menuSections(prefixType, st) {
		g := KeybindingGroup{Title: sec.title}
		for _, mr := range sec.rows {
			for _, p := range mr.parts {
				listed[p.action] = true
			}
			if mr = mr.handled(st.Handles); len(mr.parts) == 0 {
				continue
			}
			g.Bindings = append(g.Bindings, mr.build(live)...)
		}
		if len(g.Bindings) > 0 {
			groups = append(groups, g)
		}
	}

	var extra []Keybinding
	for _, b := range live.order {
		if listed[b.Action] {
			continue
		}
		listed[b.Action] = true
		extra = append(extra, Keybinding{
			Key:         joinKeyLabels(live.keys[b.Action]),
			Description: b.Desc,
			Action:      b.Action,
		})
	}
	if len(extra) > 0 {
		switch {
		case prefixType != "":
			if len(groups) == 0 {
				groups = append(groups, KeybindingGroup{})
			}
			groups[0].Bindings = append(groups[0].Bindings, extra...)
		default:
			groups = append(groups, KeybindingGroup{Title: "Other", Bindings: extra})
		}
	}
	return groups
}

func (mr menuRow) handled(handles func(string) bool) menuRow {
	if handles == nil {
		return mr
	}
	parts := slices.DeleteFunc(slices.Clone(mr.parts), func(p menuPart) bool { return !handles(p.action) })
	if len(parts) == len(mr.parts) || mr.numbered {
		if len(parts) == 0 {
			mr.parts = nil
		}
		return mr
	}
	mr.parts = parts
	names := make([]string, len(parts))
	for i, p := range parts {
		names[i] = p.desc
		if i > 0 {
			names[i] = strings.ToLower(p.desc[:1]) + p.desc[1:]
		}
	}
	mr.desc = strings.Join(names, "/")
	return mr
}

func (mr menuRow) build(live *liveScope) []Keybinding {
	first := mr.parts[0].action
	switch {
	case mr.numbered:
		keys := make([]string, len(mr.parts))
		bound := false
		for i, p := range mr.parts {
			if ks := live.keys[p.action]; len(ks) > 0 {
				keys[i] = ks[0]
				bound = true
			}
		}
		if !bound {
			return nil
		}
		return []Keybinding{{Key: numberedLabel(keys), Description: mr.desc, Action: first}}
	case len(mr.parts) == 1:
		ks := live.keys[first]
		if len(ks) == 0 {
			return nil
		}
		return []Keybinding{{Key: joinKeyLabels(ks), Description: mr.desc, Submenu: mr.submenu, Action: first}}
	}

	firsts := make([]string, 0, len(mr.parts))
	for _, p := range mr.parts {
		if ks := live.keys[p.action]; len(ks) > 0 {
			firsts = append(firsts, KeyLabel(ks[0]))
		}
	}
	if len(firsts) == len(mr.parts) {
		key := strings.Join(firsts, "/")
		if mod, ok := arrowGroup(firsts); ok {
			key = mod
			for _, l := range firsts {
				key += l[len(mod):]
			}
		}
		return []Keybinding{{Key: key, Description: mr.desc, Submenu: mr.submenu, Action: first}}
	}
	var out []Keybinding
	for _, p := range mr.parts {
		if ks := live.keys[p.action]; len(ks) > 0 {
			out = append(out, Keybinding{Key: joinKeyLabels(ks), Description: p.desc, Submenu: mr.submenu, Action: p.action})
		}
	}
	return out
}

func arrowGroup(labels []string) (string, bool) {
	mod := ""
	for i, l := range labels {
		var arrow string
		for _, a := range []string{"←", "↑", "↓", "→"} {
			if strings.HasSuffix(l, a) {
				arrow = a
			}
		}
		if arrow == "" {
			return "", false
		}
		m := strings.TrimSuffix(l, arrow)
		if i == 0 {
			mod = m
		} else if m != mod {
			return "", false
		}
	}
	return mod, true
}

func joinKeyLabels(keys []string) string {
	labels := make([]string, len(keys))
	for i, k := range keys {
		labels[i] = KeyLabel(k)
	}
	return strings.Join(labels, "/")
}

func digitKey(key string) (digit int, shifted, ok bool) {
	k := key
	if rest, found := strings.CutPrefix(strings.ToLower(k), "shift+"); found {
		k, shifted = rest, true
	}
	if len(k) != 1 {
		return 0, false, false
	}
	if k[0] >= '0' && k[0] <= '9' {
		return int(k[0] - '0'), shifted, true
	}
	if digit, found := shiftedDigitsReverse[k]; found && !shifted {
		return int(digit[0] - '0'), true, true
	}
	return 0, false, false
}

func numberedLabel(keys []string) string {
	var pieces []string
	i := 0
	for i < len(keys) {
		if keys[i] == "" {
			i++
			continue
		}
		d, sh, ok := digitKey(keys[i])
		j := i + 1
		if ok {
			for j < len(keys) {
				d2, sh2, ok2 := digitKey(keys[j])
				if !ok2 || sh2 != sh || d2 != d+(j-i) {
					break
				}
				j++
			}
		}
		if j-i >= 2 {
			last, _, _ := digitKey(keys[j-1])
			label := fmt.Sprintf("%d-%d", d, last)
			if sh {
				label = "Shift+" + label
			}
			pieces = append(pieces, label)
		} else {
			pieces = append(pieces, KeyLabel(keys[i]))
		}
		i = j
	}
	return strings.Join(pieces, "/")
}

var keyNames = map[string]string{
	"esc": "Esc", "escape": "Esc", "tab": "Tab", "enter": "⏎", "return": "⏎",
	"space": "Space", "backspace": "Backspace", "delete": "Delete", "insert": "Insert",
	"home": "Home", "end": "End", "pgup": "PgUp", "pgdown": "PgDn",
	"left": "←", "right": "→", "up": "↑", "down": "↓",
	"ctrl": "Ctrl", "alt": "Alt", "shift": "Shift", "super": "Super",
	"opt": "Opt", "option": "Opt", "cmd": "Cmd", "meta": "Meta", "hyper": "Hyper",
}

// KeyLabel is how a which-key row shows one key from the config: named keys
// and modifiers capitalised (esc is Esc, shift+tab is Shift+Tab), the arrows
// as arrows, and a printable key as it is.
func KeyLabel(key string) string {
	if utf8.RuneCountInString(key) == 1 {
		return key
	}
	parts := strings.Split(key, "+")
	if before, ok := strings.CutSuffix(key, "++"); ok {
		parts = append(strings.Split(before, "+"), "+")
	}
	for i, p := range parts {
		if name, ok := keyNames[strings.ToLower(p)]; ok {
			parts[i] = name
			continue
		}
		if len(p) >= 2 && (p[0] == 'f' || p[0] == 'F') && strings.Trim(p[1:], "0123456789") == "" {
			parts[i] = "F" + p[1:]
		}
	}
	return strings.Join(parts, "+")
}

type liveScope struct {
	keys  map[string][]string
	order []Binding
}

func (r *KeybindRegistry) liveScope(scope string) *liveScope {
	r.pressesMu.Lock()
	defer r.pressesMu.Unlock()
	if ls := r.live[scope]; ls != nil {
		return ls
	}
	if r.live == nil {
		r.live = map[string]*liveScope{}
	}
	ls := &liveScope{keys: map[string][]string{}}
	for _, b := range r.Bindings() {
		if b.Scope != scope || b.Unbound || b.Shadowed || b.Key == "" || r.hidesWithoutWindowMode(b) {
			continue
		}
		ls.keys[b.Action] = append(ls.keys[b.Action], b.Key)
		ls.order = append(ls.order, b)
	}
	r.live[scope] = ls
	return ls
}

var (
	defaultMenuRegistryOnce sync.Once
	defaultMenuRegistryVal  *KeybindRegistry
)

func defaultMenuRegistry() *KeybindRegistry {
	defaultMenuRegistryOnce.Do(func() {
		defaultMenuRegistryVal = NewKeybindRegistry(DefaultConfig())
	})
	return defaultMenuRegistryVal
}

// DefaultKeybindRegistry is the registry of the shipped keymap, built once,
// for a caller that needs the default key of an action, not the user's.
func DefaultKeybindRegistry() *KeybindRegistry { return defaultMenuRegistry() }
