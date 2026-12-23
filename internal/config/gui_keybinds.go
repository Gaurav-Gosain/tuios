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
	var spec string
	if macOSHost {
		spec = "command_palette\tmod+shift+p\tcmd+p\n" +
			"open_settings\tmod+,\n" +
			"gui_open_project\tcmd+o\n" +
			"add_machine\tmod+shift+l\n" +
			"gui_port_forwards\tcmd+alt+f\n" +
			"new_agent\tcmd+shift+n\n" +
			"gui_restart_pane\tmod+shift+r\n" +
			"gui_browser\tcmd+shift+b\n" +
			"next_workspace\tcmd+alt+]\n" +
			"prev_workspace\tcmd+alt+[\n" +
			"gui_toggle_changes\tcmd+alt+g\n" +
			"gui_toggle_files\tcmd+alt+e\n" +
			"gui_inbox\tmod+shift+a\n" +
			"prefix_next_attention\tcmd+j\n" +
			"gui_switcher\tctrl+tab\n" +
			"gui_switcher_back\tctrl+shift+tab\n" +
			"new_window\tcmd+n\n" +
			"new_session\tcmd+t\n" +
			"split_vertical\tcmd+d\n" +
			"split_horizontal\tcmd+shift+d\n" +
			"close_window\tcmd+w\n" +
			"gui_split_root_right\tmod+shift+alt+d\n" +
			"gui_split_root_down\tmod+shift+alt+e\n" +
			"toggle_zoom\tcmd+shift+enter\n" +
			"gui_pane_picker\tctrl+shift+space\n" +
			"terminal_focus_left\tcmd+alt+left\n" +
			"terminal_focus_right\tcmd+alt+right\n" +
			"focus_up\tcmd+alt+up\n" +
			"focus_down\tcmd+alt+down\n" +
			"gui_resize_left\talt+shift+left\n" +
			"gui_resize_right\talt+shift+right\n" +
			"gui_resize_up\talt+shift+up\n" +
			"gui_resize_down\talt+shift+down\n" +
			"swap_left\tctrl+shift+alt+left\n" +
			"swap_right\tctrl+shift+alt+right\n" +
			"swap_up\tctrl+shift+alt+up\n" +
			"swap_down\tctrl+shift+alt+down\n" +
			"equalize_splits\tmod+shift+=\n" +
			"rotate_split\tmod+shift+alt+r\n" +
			"gui_toggle_float\tmod+shift+alt+f\n" +
			"toggle_multifocus_active\tmod+shift+alt+i\n" +
			"gui_reopen_closed\tmod+shift+u\n" +
			"prev_session\tmod+shift+[\n" +
			"next_session\tmod+shift+]\n" +
			"gui_find\tcmd+f\n" +
			"gui_copy_mode\tmod+shift+x\n" +
			"gui_toggle_sidebar\tcmd+b\n" +
			"gui_stack_with\tcmd+alt+s\n" +
			"gui_stack_next\tcmd+alt+.\n" +
			"gui_stack_prev\tcmd+alt+,\n" +
			"gui_unstack\tcmd+alt+shift+s\n" +
			"gui_copy\tcmd+c\n" +
			"gui_paste\tcmd+v\n" +
			"gui_keys\tmod+shift+/\n" +
			"gui_quit\tcmd+q\n" +
			"gui_font_bigger\tmod+=\n" +
			"gui_font_smaller\tmod+-\n" +
			"gui_font_reset\tmod+0\n" +
			"gui_reply_mention\tmod+shift+m\n" +
			"gui_reply_preview\tmod+shift+i\n" +
			"gui_agent_artifacts\tmod+alt+a\n" +
			"gui_popup_close\tmod+alt+w\n" +
			"gui_learn_tour\tmod+alt+l\n" +
			"gui_learn_tutor\tmod+alt+u\n" +
			"gui_quit_all\tcmd+alt+q\n" +
			"gui_new_session_home\tcmd+shift+t\n" +
			"new_worktree\tcmd+alt+t\n" +
			"gui_resume_conversation\tcmd+shift+o\n" +
			"rename_session\tcmd+r\n" +
			"prefix_close_session\tcmd+shift+w\n" +
			"gui_find_next\tcmd+g\n" +
			"gui_find_prev\tcmd+shift+g\n" +
			"gui_browser_address\tcmd+l\n" +
			"gui_toggle_right_sidebar\tcmd+alt+b\n" +
			"next_window\tcmd+]\n" +
			"prev_window\tcmd+["
	} else {
		spec = "command_palette\tmod+shift+p\n" +
			"open_settings\tmod+,\n" +
			"gui_open_project\tctrl+shift+o\n" +
			"add_machine\tmod+shift+l\n" +
			"gui_port_forwards\tctrl+alt+f\n" +
			"new_agent\talt+shift+n\n" +
			"gui_restart_pane\tmod+shift+r\n" +
			"gui_browser\talt+shift+b\n" +
			"next_workspace\talt+pgdown\n" +
			"prev_workspace\talt+pgup\n" +
			"gui_toggle_changes\tctrl+shift+g\n" +
			"gui_toggle_files\tctrl+alt+e\n" +
			"gui_inbox\tmod+shift+a\n" +
			"prefix_next_attention\tctrl+shift+j\n" +
			"gui_switcher\tctrl+tab\n" +
			"gui_switcher_back\tctrl+shift+tab\n" +
			"new_window\tctrl+shift+n\n" +
			"new_session\tctrl+shift+t\n" +
			"split_vertical\tctrl+shift+d\n" +
			"split_horizontal\tctrl+shift+e\n" +
			"close_window\tctrl+shift+w\n" +
			"gui_split_root_right\tmod+shift+alt+d\n" +
			"gui_split_root_down\tmod+shift+alt+e\n" +
			"toggle_zoom\tctrl+shift+enter\n" +
			"gui_pane_picker\tctrl+shift+space\n" +
			"terminal_focus_left\talt+left\n" +
			"terminal_focus_right\talt+right\n" +
			"focus_up\talt+up\n" +
			"focus_down\talt+down\n" +
			"gui_resize_left\talt+shift+left\n" +
			"gui_resize_right\talt+shift+right\n" +
			"gui_resize_up\talt+shift+up\n" +
			"gui_resize_down\talt+shift+down\n" +
			"swap_left\tctrl+shift+alt+left\n" +
			"swap_right\tctrl+shift+alt+right\n" +
			"swap_up\tctrl+shift+alt+up\n" +
			"swap_down\tctrl+shift+alt+down\n" +
			"equalize_splits\tmod+shift+=\n" +
			"rotate_split\tmod+shift+alt+r\n" +
			"gui_toggle_float\tmod+shift+alt+f\n" +
			"toggle_multifocus_active\tmod+shift+alt+i\n" +
			"gui_reopen_closed\tmod+shift+u\n" +
			"prev_session\tmod+shift+[\n" +
			"next_session\tmod+shift+]\n" +
			"gui_find\tctrl+shift+f\n" +
			"gui_copy_mode\tmod+shift+x\n" +
			"gui_toggle_sidebar\tctrl+shift+b\n" +
			"gui_stack_with\tctrl+alt+s\n" +
			"gui_stack_next\tctrl+alt+.\n" +
			"gui_stack_prev\tctrl+alt+,\n" +
			"gui_unstack\tctrl+alt+shift+s\n" +
			"gui_copy\tctrl+shift+c\n" +
			"gui_paste\tctrl+shift+v\n" +
			"gui_keys\tmod+shift+/\n" +
			"gui_quit\tctrl+shift+q\n" +
			"gui_font_bigger\tmod+=\n" +
			"gui_font_smaller\tmod+-\n" +
			"gui_font_reset\tmod+0\n" +
			"gui_reply_mention\tmod+shift+m\n" +
			"gui_reply_preview\tmod+shift+i\n" +
			"gui_agent_artifacts\tmod+alt+a\n" +
			"gui_popup_close\tmod+alt+w\n" +
			"gui_learn_tour\tmod+alt+l\n" +
			"gui_learn_tutor\tmod+alt+u"
	}
	kb := parseKeybindTable(spec)
	wsMod := "alt+"
	if macOSHost {
		wsMod = "cmd+"
	}
	for n := '1'; n <= '9'; n++ {
		d := string(n)
		kb["switch_workspace_"+d] = []string{wsMod + d}
		kb["move_and_follow_"+d] = []string{"ctrl+shift+alt+" + d}
		kb["send_to_workspace_"+d] = []string{"ctrl+alt+" + d}
	}
	return kb
}
