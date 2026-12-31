package app

import (
	"strings"
	"testing"
)

func TestReadOnlyResetDoesNotClaimSuccess(t *testing.T) {
	m := searchOS(t)
	m.ConfigReadOnly = true
	m.UserConfig.Keybindings.NestExitKey = "f10"
	focusSetting(t, m, "Behavior", "Keys: nest exit key")
	cmd := m.SettingsResetSelected()
	if cmd != nil || len(m.settingsUndo) != 0 || m.UserConfig.Keybindings.NestExitKey != "f10" {
		t.Fatal("The refused reset changed the setting or its history.")
	}
	for _, n := range m.Notifications {
		if strings.Contains(n.Message, "ctrl+z") {
			t.Errorf("A refused change offered Undo. Got %q", n.Message)
		}
	}
}
