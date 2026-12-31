package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/commands"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestOneNameForAnAction holds the key card and the menu of a pane to the
// names of the palette: the name of the command, or its short name.
func TestOneNameForAnAction(t *testing.T) {
	same := map[string]string{
		"toggle_zoom": "prefix_fullscreen", "rename_window": "prefix_rename_window", "window_prefix_rename": "prefix_rename_window",
		"minimize_window": "minimize_prefix_focused", "prefix_toggle_tiling": "toggle_tiling", "prefix_close_session": "",
		"terminal_focus_left": "", "swap_left": "", "hints": "",
	}
	check := func(where, action, label string) {
		t.Helper()
		if id, ok := same[action]; ok {
			action = id
		}
		c := commands.Lookup(action)
		if c == nil || strings.HasPrefix(action, "workspace_prefix_switch_") {
			return
		}
		if label != c.Name && label != c.Label {
			t.Errorf("%s calls %s %q. The palette calls it %q, short %q.", where, action, label, c.Name, c.Label)
		}
	}
	for _, menu := range []string{"", "window", "minimize", "workspace", "debug", "tape", "layout"} {
		for _, g := range config.PrefixMenuGroups(nil, menu, config.MenuState{Daemon: true, Minimized: -1}) {
			for _, b := range g.Bindings {
				if !strings.Contains(b.Description, "/") {
					check("The key card", b.Action, b.Description)
				}
			}
		}
	}
	for where, rows := range map[string][]menuRow{"The pane menu": menuPaneRows, "The dock menu": menuDockRows, "The desktop menu": menuDesktopRows, "The minimized menu": menuDockItemRows} {
		for _, r := range rows {
			check(where, r.action, r.label)
		}
	}
}
