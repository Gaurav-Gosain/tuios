package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestHelpExactChord(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Keybindings = config.DefaultKeybindingsFor("tmux")
	cats := GetHelpCategories(config.NewKeybindRegistry(cfg), &config.Global)
	for key, action := range map[string]string{
		"ctrl+b c": "new_workspace", "Ctrl+B c": "new_workspace",
		"ctrl+b x": "close_window", "Ctrl+B X": "prefix_close_session",
	} {
		got := SearchBindings(key, cats)
		if len(got) == 0 || got[0].Action != action {
			t.Errorf("want %s for %s, got %v", action, key, got[:min(len(got), 2)])
		}
	}
}
