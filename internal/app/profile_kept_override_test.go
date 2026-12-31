package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestSimpleProfileReportsAnOverrideItKept(t *testing.T) {
	path := useTempConfig(t)
	file := filepath.Join(filepath.Dir(path), "shared.toml")
	const original = "[appearance]\ndockbar_position = 'top'\n"
	if err := os.WriteFile(file, []byte(original), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("include = ['shared.toml']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	m := NewOS(OSOptions{UserConfig: cfg})
	msg := m.turnOnSimple()().(simpleOverridesMsg)
	if msg.err != nil || len(msg.overrides) != 1 {
		t.Fatalf("Expected one override. Got %v.", msg)
	}
	m.handleSimpleOverrides(msg)
	m.Width, m.Height = 120, 40
	m.EffectiveWidth, m.EffectiveHeight = 120, 40
	m.renderSimpleAsk()
	save := m.SimpleAskActivate(simpleAskRowUse)
	if save == nil {
		t.Fatal("The dialog did not start a save.")
	}
	result := save().(welcomeSavedMsg)
	if !result.wrote || result.err == nil || !strings.Contains(result.err.Error(), "shared.toml") || strings.Contains(result.note, "removed") {
		t.Fatalf("The warning does not identify the retained setting. Got %+v.", result)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != original {
		t.Fatal("The shared file changed.")
	}
	loaded, err := config.LoadUserConfig()
	if err != nil || !loaded.Simple() || loaded.Appearance.DockbarPosition != "top" {
		t.Fatal("Expected the Simple profile and the original dock setting.")
	}
}
