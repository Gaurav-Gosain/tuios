package app

import (
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestProfileAfterReloadKeepsSpotlightUnset(t *testing.T) {
	path := useTempConfig(t)
	const original = "[appearance]\nborder_style = 'thick'\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	m := NewOS(OSOptions{UserConfig: cfg})
	m.ApplyReloadedConfig(cfg)
	msg := m.writeProfile(config.ProfileSimple, nil, "")().(welcomeSavedMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	got, err := config.LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Simple() || got.Spotlight.Enabled != nil {
		t.Errorf("saved profile %q with spotlight enabled = %v", got.Profile, got.Spotlight.Enabled)
	}
}
