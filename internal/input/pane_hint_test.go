package input

import (
	tea "charm.land/bubbletea/v2"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestPaneTypingHintForUnusedLetter(t *testing.T) {
	for _, key := range []string{"i", "v"} {
		t.Run(key, func(t *testing.T) {
			cfg := config.DefaultConfig()
			cfg.Keybindings.ModeControl["enter_terminal_mode"] = []string{key}
			o := testOS(testPane(t, "one", 0, 0, 70, 20, 1))
			o.KeybindRegistry = config.NewKeybindRegistry(cfg)
			press := func(r rune) { HandleWindowManagementModeKey(tea.KeyPressMsg{Code: r, Text: string(r)}, o) }
			press('e')
			press('e')
			if o.Mode != app.WindowManagementMode || len(o.Notifications) != 1 || o.Notifications[0].Message != "Press "+key+" to type in the pane." {
				t.Fatalf("unused letter: %+v", o.Notifications)
			}
			press(rune(key[0]))
			if o.Mode != app.TerminalMode || len(o.Notifications) != 1 || o.Notifications[0].Message != "Terminal mode" {
				t.Fatalf("bound letter: %+v", o.Notifications)
			}
			o.ExitTerminalMode()
			o.DismissNotifications()
			press('e')
			if len(o.Notifications) != 0 {
				t.Fatal("hint came back")
			}
		})
	}
}
