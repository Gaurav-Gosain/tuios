package config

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
