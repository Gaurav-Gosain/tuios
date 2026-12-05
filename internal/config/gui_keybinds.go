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
}

func getDefaultGUIKeybinds() map[string][]string {
	mac := func(onMac, other string) []string {
		if macOSHost {
			return []string{onMac}
		}
		return []string{other}
	}
	kb := map[string][]string{
		"command_palette":          {"mod+shift+p"},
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
		"toggle_zoom":              mac("cmd+shift+enter", "ctrl+shift+z"),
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
		"rotate_split":             {"mod+shift+r"},
		"gui_toggle_float":         {"mod+shift+alt+f"},
		"toggle_multifocus_active": {"mod+shift+alt+i"},
		"gui_reopen_closed":        {"mod+shift+u"},
		"prev_session":             {"mod+shift+["},
		"next_session":             {"mod+shift+]"},
		"gui_find":                 mac("cmd+f", "ctrl+shift+f"),
		"gui_copy_mode":            {"mod+shift+x"},
		"gui_toggle_sidebar":       mac("cmd+b", "ctrl+shift+b"),
		"gui_copy":                 mac("cmd+c", "ctrl+shift+c"),
		"gui_paste":                mac("cmd+v", "ctrl+shift+v"),
		"gui_keys":                 {"mod+shift+/"},
		"gui_quit":                 mac("cmd+q", "ctrl+shift+q"),
		"gui_font_bigger":          {"mod+="},
		"gui_font_smaller":         {"mod+-"},
		"gui_font_reset":           {"mod+0"},
		"open_settings":            {"mod+,"},
	}
	for n := '1'; n <= '9'; n++ {
		kb["switch_workspace_"+string(n)] = mac("cmd+"+string(n), "alt+"+string(n))
		kb["move_and_follow_"+string(n)] = []string{"ctrl+shift+alt+" + string(n)}
		kb["send_to_workspace_"+string(n)] = []string{"ctrl+alt+" + string(n)}
	}
	return kb
}
