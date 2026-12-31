package config

import "testing"

func TestPrivacyKeyLeavesATakenKeyAlone(t *testing.T) {
	cfg, err := ParseUserConfig([]byte("[keybindings.window_management]\nscroll_consume = [\"Y\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := NewKeybindRegistry(cfg).GetAction("Y"); got != "scroll_consume" {
		t.Errorf("Y runs %q, want scroll_consume", got)
	}
	cfg, err = ParseUserConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := NewKeybindRegistry(cfg).GetAction("Y"); got != "toggle_privacy" {
		t.Errorf("Y runs %q by default, want toggle_privacy", got)
	}
}
