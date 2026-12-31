package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestUnbindFindsKeyInMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	src := `[keybindings.window_management]
new_window = ["n"]
[keybindings.prefix_mode]
"enter_mode:resize" = ["f11"]
[keybindings.modes.resize.keys]
new_window = ["f12", "z"]
`
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	config.SetConfigOverride(path)
	t.Cleanup(func() { config.SetConfigOverride("") })
	if err := keybindsUnbind("new_window", "f12"); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Keybindings.Modes["resize"].Keys["new_window"]; !slices.Equal(got, []string{"z"}) {
		t.Errorf("mode keys = %v", got)
	}
	if got := cfg.Keybindings.WindowManagement["new_window"]; !slices.Equal(got, []string{"n"}) {
		t.Errorf("window keys = %v", got)
	}
}
