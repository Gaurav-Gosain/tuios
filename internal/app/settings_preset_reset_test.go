package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestResetUsesKeyPreset(t *testing.T) {
	for _, tc := range []struct{ preset, label, path, override, want string }{
		{"screen", "Keys: leader key", "keybindings.leader_key", "ctrl+b", "ctrl+a"},
		{"screen", "Keys: leader twice", "keybindings.leader_twice", "send", "last_workspace"},
		{"zellij", "Keys: lock", "keybindings.lock", "false", "true"},
	} {
		m := searchOS(t)
		m.UserConfig.Keybindings.Preset = tc.preset
		if err := config.SetFileKeyText(m.UserConfig, tc.path, tc.override); err != nil {
			t.Fatal(err)
		}
		item := focusSetting(t, m, "Behavior", tc.label)
		if !m.settingDiffers(&item) || item.resetShown != tc.want {
			t.Errorf("%s gives default %q, want %q", tc.path, item.resetShown, tc.want)
		}
		m.SettingsResetSelected()
		if got := config.FileKeyText(m.UserConfig, tc.path); got != tc.want {
			t.Errorf("%s reset to %q, want %q", tc.path, got, tc.want)
		}
	}
}
