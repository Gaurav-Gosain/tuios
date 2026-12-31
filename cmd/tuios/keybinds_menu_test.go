package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFreePersistsMenuItems(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	src := `[keybindings.prefix_mode]
"open_menu:arrange" = ["f11"]
[menus.arrange]
items = [{action="split_vertical", label="Split", key=["opt+f12", "z"]}]
`
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	config.SetConfigOverride(path)
	t.Cleanup(func() { config.SetConfigOverride("") })
	if err := keybindsFree("alt+f12"); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	r := config.NewKeybindRegistry(cfg)
	if r.GetMenuAction("arrange", "alt+f12") != "" || r.GetMenuAction("arrange", "z") != "split_vertical" {
		t.Fatalf("keys after reload = %v", cfg.Keybindings.Menus["arrange"].Keys)
	}
	rows, _, _ := cfg.MenuRows("arrange")
	if len(rows) != 1 || rows[0].Label != "Split" {
		t.Fatalf("menu rows = %v", rows)
	}
}
