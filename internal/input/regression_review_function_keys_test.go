package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestReviewFunctionKeyHintMatchesKeyboard(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Keybindings.Review[config.ActionReviewNextHunk] = []string{"f6", "alt+f13", "f63"}
	reg := config.NewKeybindRegistry(cfg)
	o := &app.OS{KeybindRegistry: reg}
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyF6}, {Code: tea.KeyF13, Mod: tea.ModAlt}, {Code: tea.KeyF63}} {
		press, ok := hintKeyPress(key.Keystroke())
		if !ok || press.Code != key.Code || press.Mod != key.Mod {
			t.Fatalf("The hint for %s gave %v, %v.", key.Keystroke(), press, ok)
		}
		if got := tableAction(o, press, reg, config.TableReview); got != config.ActionReviewNextHunk {
			t.Errorf("The hint for %s gave %q.", key.Keystroke(), got)
		}
	}
	for _, bad := range []string{"f0", "f01", "f64"} {
		if _, ok := hintKeyPress(bad); ok {
			t.Errorf("The hint accepts %q.", bad)
		}
	}
}
