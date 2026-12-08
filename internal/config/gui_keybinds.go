package config

// GUIActionDescriptions describes the actions only a GUI client runs. They are
// kept apart from ActionDescriptions because no key handler in internal/input
// runs them, and every name there must be one that a terminal key can run.
var GUIActionDescriptions = map[string]string{
	"gui_inbox":            "Open the agents view",
	"gui_switcher":         "Switch to a recent pane. A quick tap goes to the last pane",
	"gui_switcher_back":    "Move back in the recent pane list",
	"gui_split_root_right": "Add a pane at the right of the whole stage",
	"gui_split_root_down":  "Add a pane at the bottom of the whole stage",
	"gui_pane_picker":      "Pick a pane by its letter",
	"gui_resize_left":      "Move the pane's edge 2 columns left",
	"gui_resize_right":     "Move the pane's edge 2 columns right",
	"gui_resize_up":        "Move the pane's edge 1 row up",
	"gui_resize_down":      "Move the pane's edge 1 row down",
	"gui_toggle_float":     "Float or tile the pane",
	"gui_reopen_closed":    "Open the last closed pane again",
	"gui_find":             "Find text in the pane's history",
	"gui_copy_mode":        "Start copy mode in the pane",
	"gui_toggle_sidebar":   "Show or hide the sidebar",
	"gui_copy":             "Copy the selection",
	"gui_paste":            "Paste",
	"gui_keys":             "Show every key",
	"gui_quit":             "Quit the app. Sessions keep running",
	"gui_font_bigger":      "Make the text bigger",
	"gui_font_smaller":     "Make the text smaller",
	"gui_font_reset":       "Reset the text size",

	"gui_install_cli":          "Install the command line tool",
	"gui_quit_all":             "Quit the app and end all sessions",
	"gui_new_session_home":     "Make a session in the home folder",
	"gui_open_project":         "Open a project folder as a session",
	"gui_resume_conversation":  "Resume an agent conversation",
	"gui_restart_pane":         "Restart the pane",
	"gui_find_next":            "Find the next match",
	"gui_find_prev":            "Find the previous match",
	"gui_browser":              "Open a browser pane",
	"gui_browser_address":      "Go to the address bar of the browser pane",
	"gui_stack_with":           "Stack the focused pane with another pane",
	"gui_stack_next":           "Open the next pane in the stack",
	"gui_stack_prev":           "Open the previous pane in the stack",
	"gui_unstack":              "Take the focused pane out of its stack",
	"gui_toggle_changes":       "Show or hide the changes panel",
	"gui_toggle_files":         "Show or hide the files panel",
	"gui_toggle_right_sidebar": "Show or hide the right sidebar",
	"gui_quick_terminal":       "Show or hide the quick terminal, from any app",
	"gui_port_forwards":        "Reach a port on a linked machine from this machine",
	"gui_move_session":         "Move the session to a project",
	"gui_rename_project":       "Rename the project of the session",
	"gui_reply_mention":        "Name a pane, an agent or a file in the reply",
	"gui_reply_preview":        "Show the newest image of the reply at full size",
	"gui_agent_artifacts":      "Show what the selected agent has shown, such as a TML form",
	"gui_popup_close":          "Close the popup that is open over the panes",
	"gui_learn_tour":           "Start a short tour of the guios keys",
	"gui_learn_tutor":          "Open the tuios tutor in a popup",
	"gui_celebrate":            "Celebrate: a burst of confetti over the pane",
}

// GUIMenuIDs maps each id of a guios menu command to the action it runs. The
// id is internal to guios. The action is the name config.toml binds in
// [keybindings.gui], and CanonicalAction reads an id as its action.
var GUIMenuIDs = func() map[string]string {
	m := map[string]string{
		"settings.open": "open_settings", "cli.install": "gui_install_cli", "app.quitAll": "gui_quit_all",
		"session.new": "new_session", "session.newHome": "gui_new_session_home", "session.newWorktree": "new_worktree",
		"project.open": "gui_open_project", "host.add": "add_machine", "palette.open": "command_palette",
		"conversation.resume": "gui_resume_conversation", "session.attention": "prefix_next_attention",
		"agents.toggle": "gui_inbox", "agents.new": "new_agent", "session.next": "next_session",
		"session.previous": "prev_session", "session.rename": "rename_session", "pane.restart": "gui_restart_pane",
		"pane.close": "close_window", "session.close": "prefix_close_session",
		"find.open": "gui_find", "find.next": "gui_find_next", "find.previous": "gui_find_prev",
		"pane.new": "new_window", "pane.split.right": "split_vertical", "pane.split.down": "split_horizontal",
		"pane.browser": "gui_browser", "browser.address": "gui_browser_address", "pane.zoom": "toggle_zoom",
		"pane.stack.with": "gui_stack_with", "pane.stack.next": "gui_stack_next", "pane.stack.previous": "gui_stack_prev", "pane.unstack": "gui_unstack",
		"pane.next": "next_window", "pane.previous": "prev_window",
		"pane.left": "terminal_focus_left", "pane.right": "terminal_focus_right", "pane.up": "focus_up", "pane.down": "focus_down",
		"layout.bsp": "layout_bsp", "layout.master": "layout_master_stack", "layout.scrolling": "layout_scrolling",
		"layout.floating": "layout_off", "layout.next": "cycle_layout", "layout.tiling": "toggle_tiling",
		"layout.rotate": "rotate_split", "layout.equalize": "equalize_splits", "layout.float": "gui_toggle_float",
		"layout.save": "layout_prefix_save", "layout.load": "layout_prefix_load",
		"layout.master.position": "cycle_master_position", "layout.master.add": "add_master",
		"layout.master.remove": "remove_master", "layout.master.swap": "swap_with_master", "layout.master.focus": "focus_master",
		"layout.scroll.width": "scroll_cycle_width", "layout.scroll.max": "scroll_maximize",
		"layout.scroll.consume": "scroll_consume", "layout.scroll.expel": "scroll_expel",
		"layout.scroll.moveLeft": "scroll_move_left", "layout.scroll.moveRight": "scroll_move_right",
		"layout.snap.left": "snap_left", "layout.snap.right": "snap_right", "layout.snap.full": "snap_fullscreen",
		"layout.snap.unsnap": "unsnap",
		"workspace.next":     "next_workspace", "workspace.previous": "prev_workspace", "workspace.new": "new_workspace",
		"sidebar.toggle": "gui_toggle_sidebar", "changes.toggle": "gui_toggle_changes", "files.toggle": "gui_toggle_files",
		"rightSidebar.toggle": "gui_toggle_right_sidebar",
		"text.bigger":         "gui_font_bigger", "text.smaller": "gui_font_smaller", "text.reset": "gui_font_reset",
		"quickTerminal.toggle": "gui_quick_terminal",
		"theme.pick":           "theme_picker", "theme.edit": "edit_theme",
		"machine.forwards": "gui_port_forwards",
		"session.color":    "set_session_accent", "pane.color": "set_accent",
		"session.space": "gui_move_session", "space.rename": "gui_rename_project",
		"reply.mention": "gui_reply_mention", "reply.preview": "gui_reply_preview",
		"agents.artifacts": "gui_agent_artifacts",
		"popup.close":      "gui_popup_close",
		"learn.tour":       "gui_learn_tour",
		"learn.tutor":      "gui_learn_tutor",
		"view.celebrate":   "gui_celebrate",
	}
	for n := '1'; n <= '9'; n++ {
		m["workspace."+string(n)] = "switch_workspace_" + string(n)
		m["pane.workspace."+string(n)] = "move_and_follow_" + string(n)
	}
	return m
}()

func getDefaultGUIKeybinds() map[string][]string {
	mac := func(onMac, other string) []string {
		if macOSHost {
			return []string{onMac}
		}
		return []string{other}
	}
	kb := map[string][]string{
		"command_palette":          {"mod+shift+p"},
		"open_settings":            {"mod+,"},
		"gui_open_project":         mac("cmd+o", "ctrl+shift+o"),
		"add_machine":              {"mod+shift+l"},
		"gui_port_forwards":        mac("cmd+alt+f", "ctrl+alt+f"),
		"new_agent":                mac("cmd+shift+n", "alt+shift+n"),
		"gui_restart_pane":         {"mod+shift+r"},
		"gui_browser":              mac("cmd+shift+b", "alt+shift+b"),
		"next_workspace":           mac("cmd+alt+]", "alt+pgdown"),
		"prev_workspace":           mac("cmd+alt+[", "alt+pgup"),
		"gui_toggle_changes":       mac("cmd+alt+g", "ctrl+shift+g"),
		"gui_toggle_files":         mac("cmd+alt+e", "ctrl+alt+e"),
		"gui_inbox":                {"mod+shift+a"},
		"prefix_next_attention":    mac("cmd+j", "ctrl+shift+j"),
		"gui_switcher":             {"ctrl+tab"},
		"gui_switcher_back":        {"ctrl+shift+tab"},
		"new_window":               mac("cmd+n", "ctrl+shift+n"),
		"new_session":              mac("cmd+t", "ctrl+shift+t"),
		"split_vertical":           mac("cmd+d", "ctrl+shift+d"),
		"split_horizontal":         mac("cmd+shift+d", "ctrl+shift+e"),
		"close_window":             mac("cmd+w", "ctrl+shift+w"),
		"gui_split_root_right":     {"mod+shift+alt+d"},
		"gui_split_root_down":      {"mod+shift+alt+e"},
		"toggle_zoom":              mac("cmd+shift+enter", "ctrl+shift+enter"),
		"gui_pane_picker":          {"ctrl+shift+space"},
		"terminal_focus_left":      mac("cmd+alt+left", "alt+left"),
		"terminal_focus_right":     mac("cmd+alt+right", "alt+right"),
		"focus_up":                 mac("cmd+alt+up", "alt+up"),
		"focus_down":               mac("cmd+alt+down", "alt+down"),
		"gui_resize_left":          {"alt+shift+left"},
		"gui_resize_right":         {"alt+shift+right"},
		"gui_resize_up":            {"alt+shift+up"},
		"gui_resize_down":          {"alt+shift+down"},
		"swap_left":                {"ctrl+shift+alt+left"},
		"swap_right":               {"ctrl+shift+alt+right"},
		"swap_up":                  {"ctrl+shift+alt+up"},
		"swap_down":                {"ctrl+shift+alt+down"},
		"equalize_splits":          {"mod+shift+="},
		"rotate_split":             {"mod+shift+alt+r"},
		"gui_toggle_float":         {"mod+shift+alt+f"},
		"toggle_multifocus_active": {"mod+shift+alt+i"},
		"gui_reopen_closed":        {"mod+shift+u"},
		"prev_session":             {"mod+shift+["},
		"next_session":             {"mod+shift+]"},
		"gui_find":                 mac("cmd+f", "ctrl+shift+f"),
		"gui_copy_mode":            {"mod+shift+x"},
		"gui_toggle_sidebar":       mac("cmd+b", "ctrl+shift+b"),
		"gui_stack_with":           mac("cmd+alt+s", "ctrl+alt+s"),
		"gui_stack_next":           mac("cmd+alt+.", "ctrl+alt+."),
		"gui_stack_prev":           mac("cmd+alt+,", "ctrl+alt+,"),
		"gui_unstack":              mac("cmd+alt+shift+s", "ctrl+alt+shift+s"),
		"gui_copy":                 mac("cmd+c", "ctrl+shift+c"),
		"gui_paste":                mac("cmd+v", "ctrl+shift+v"),
		"gui_keys":                 {"mod+shift+/"},
		"gui_quit":                 mac("cmd+q", "ctrl+shift+q"),
		"gui_font_bigger":          {"mod+="},
		"gui_font_smaller":         {"mod+-"},
		"gui_font_reset":           {"mod+0"},
		"gui_reply_mention":        {"mod+shift+m"},
		"gui_reply_preview":        {"mod+shift+i"},
		"gui_agent_artifacts":      {"mod+alt+a"},
		"gui_popup_close":          {"mod+alt+w"},
		"gui_learn_tour":           {"mod+alt+l"},
		"gui_learn_tutor":          {"mod+alt+u"},
	}
	if macOSHost {
		kb["command_palette"] = append(kb["command_palette"], "cmd+p")
		for action, key := range map[string]string{
			"gui_quit_all": "cmd+alt+q", "gui_new_session_home": "cmd+shift+t", "new_worktree": "cmd+alt+t",
			"gui_resume_conversation": "cmd+shift+o", "rename_session": "cmd+r", "prefix_close_session": "cmd+shift+w",
			"gui_find_next": "cmd+g", "gui_find_prev": "cmd+shift+g", "gui_browser_address": "cmd+l",
			"gui_toggle_right_sidebar": "cmd+alt+b", "next_window": "cmd+]", "prev_window": "cmd+[",
		} {
			kb[action] = []string{key}
		}
	}
	for n := '1'; n <= '9'; n++ {
		kb["switch_workspace_"+string(n)] = mac("cmd+"+string(n), "alt+"+string(n))
		kb["move_and_follow_"+string(n)] = []string{"ctrl+shift+alt+" + string(n)}
		kb["send_to_workspace_"+string(n)] = []string{"ctrl+alt+" + string(n)}
	}
	return kb
}
