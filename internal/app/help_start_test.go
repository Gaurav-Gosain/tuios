package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestHelpSearchStartsWithUsefulKeys(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.UserConfig.Keybindings.LeaderKey = "ctrl+a"
	m.KeybindRegistry = config.NewKeybindRegistry(m.UserConfig)
	m.IsDaemonSession = true
	m.HelpSearchMode = true
	screen := func() string {
		out, _ := m.RenderHelpMenu()
		return kitPlain(m, "help", out)
	}
	got := screen()
	for _, want := range []string{"ctrl+a c", "ctrl+a n", "ctrl+a z", "ctrl+a x", "ctrl+a d"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in empty search:\n%s", want, got)
			break
		}
	}
	m.SetHelpSearchQuery("zzzzzzzzzzzzzz")
	if got = screen(); !strings.Contains(got, "No matching") || !strings.Contains(got, "ctrl+u") {
		t.Errorf("missing the recovery key:\n%s", got)
	}
}
