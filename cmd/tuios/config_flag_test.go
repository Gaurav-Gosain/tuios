package main

import (
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/adrg/xdg"
)

func TestConfigBeforeCommand(t *testing.T) {
	prev, ran := interfaceFlags, ranCommand
	t.Cleanup(func() { interfaceFlags, ranCommand = prev, ran; config.SetConfigOverride("") })
	dir := t.TempDir()
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(dir, "empty"))
	xdg.Reload()
	for _, path := range [][]string{{"tape", "play"}, {"ssh"}, {"attach"}} {
		config.SetConfigOverride("")
		root := newRootCommand()
		cmd, _, err := root.Find(path)
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(dir, "alt.toml")
		if err := cmd.Flags().Set("config", want); err != nil {
			t.Fatal(err)
		}
		if err := root.PersistentPreRunE(cmd, nil); err != nil {
			t.Fatal(err)
		}
		if got, err := config.GetConfigPath(); err != nil || got != want {
			t.Errorf("%v resolved %q, want %q: %v", path, got, want, err)
		}
	}
}
