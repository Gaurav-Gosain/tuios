package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestTmuxFirstPaneHint(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.IsDaemonSession = true
	m.DaemonClient = &session.TUIClient{}
	m.UserConfig.Keybindings = config.DefaultKeybindingsFor("tmux")
	m.UserConfig.Keybindings.Preset = "tmux"
	m.KeybindRegistry = config.NewKeybindRegistry(m.UserConfig)
	box := ansi.Strip(m.welcomeBox(64, 22))
	for _, want := range []string{"first pane", "new session", "help", "settings"} {
		if !strings.Contains(box, want) {
			t.Fatalf("lost %q in %s", want, box)
		}
	}
}
