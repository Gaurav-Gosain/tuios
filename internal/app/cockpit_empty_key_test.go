package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestEmptyAgentsShowsConfiguredKey(t *testing.T) {
	for _, key := range []string{"f6", ""} {
		m := inboxOS(t, zeroSettle())
		cfg := config.DefaultConfig()
		cfg.Keybindings.Inbox[config.ActionInboxNewAgent] = nil
		if key != "" {
			cfg.Keybindings.Inbox[config.ActionInboxNewAgent] = []string{key}
		}
		m.KeybindRegistry = config.NewKeybindRegistry(cfg)
		m.OpenInbox("")
		got := inboxText(m)
		if !strings.Contains(got, "No agents yet.") || strings.Contains(got, "n New agent") || strings.Contains(got, "with n,") {
			t.Errorf("wrong shortcut for %q: %s", key, got)
		}
		if key != "" && (!strings.Contains(got, "Press f6") || !strings.Contains(got, "f6 New agent")) {
			t.Errorf("the text and the button must show the same key: %s", got)
		}
		if key == "" && !strings.Contains(got, "Click New agent") {
			t.Errorf("no way to open the form without a binding: %s", got)
		}
	}
}
