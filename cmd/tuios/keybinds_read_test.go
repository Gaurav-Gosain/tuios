package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adrg/xdg"
)

func TestKeyQueriesLeaveFirstStartAlone(t *testing.T) {
	home := t.TempDir()
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_CONFIG_DIRS", t.TempDir())
	xdg.Reload()
	path := filepath.Join(home, "tuios", "config.toml")
	for name, read := range map[string]func() error{
		"list":       func() error { return listKeybindings(true) },
		"custom":     listCustomKeybindings,
		"doctor":     func() error { return keybindsDoctor(true, "") },
		"explain":    func() error { return keybindsExplain("f5", true, "") },
		"preset":     func() error { return keybindsPreset("") },
		"cheatsheet": func() error { return keybindsCheatSheet("", true) },
	} {
		captureLargeStdout(t, func() {
			if err := read(); err != nil && name != "cheatsheet" {
				t.Errorf("%s: %v", name, err)
			}
		})
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s created a config file", name)
		}
	}
}

func TestKeyDoctorRejectsBrokenConfig(t *testing.T) {
	home := t.TempDir()
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_CONFIG_DIRS", t.TempDir())
	xdg.Reload()
	dir := filepath.Join(home, "tuios")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[keybindings"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, read := range []func() error{func() error { return keybindsDoctor(true, "") }, func() error { return keybindsExplain("f5", true, "") }} {
		var err error
		out := captureLargeStdout(t, func() { err = read() })
		if err == nil || out != "" {
			t.Fatalf("got %d bytes and error %v", len(out), err)
		}
	}
}
