package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestHelpSearchPaneNames(t *testing.T) {
	for _, preset := range []string{"", "tmux"} {
		cfg := config.DefaultConfig()
		if preset != "" {
			cfg.Keybindings = config.DefaultKeybindingsFor(preset)
			off := false
			cfg.Keybindings.WindowMode = &off
		}
		cats := GetHelpCategories(config.NewKeybindRegistry(cfg), &config.Global)
		for query, action := range map[string]string{
			"new pane": "new_window", "close pane": "close_window", "zoom pane": "prefix_fullscreen",
			"next pane": "prefix_next_window", "new window": "new_window",
			"open pane": "new_window", "switch pane": "prefix_next_window",
			"open a pane": "new_window", "close a pane": "close_window",
		} {
			hits := SearchBindings(query, cats)
			if len(hits) == 0 || hits[0].Action != action || hits[0].Category == HelpCategorySidebar {
				t.Errorf("%q with %q: want %s first, got %v", query, preset, action, hits[:min(2, len(hits))])
			}
		}
	}
}
