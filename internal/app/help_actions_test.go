package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestHelpQuickActions(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.UserConfig.Keybindings = config.DefaultKeybindingsFor("tmux")
	m.UserConfig.Keybindings.Preset = "tmux"
	m.UserConfig.Keybindings.LeaderKey = "ctrl+a"
	m.KeybindRegistry = config.NewKeybindRegistry(m.UserConfig)
	m.HelpCategory = 0
	out, _ := m.RenderHelpMenu()
	plain := strings.ToLower(kitPlain(m, "help", out))
	for _, want := range []string{"ctrl+a", "split", "swap", "tmux pane", "new window"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("lost %q in %s", want, plain)
		}
	}
}
