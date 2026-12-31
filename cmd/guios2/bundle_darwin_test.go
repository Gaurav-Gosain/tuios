package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/prefs"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/adrg/xdg"
)

func TestMacBundledTuios(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Test app.app", "Contents", "MacOS")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe, helper := filepath.Join(dir, "guios"), filepath.Join(dir, "tuios")
	if err := os.WriteFile(helper, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := bundledTuios(exe); got != "" {
		t.Errorf("nonexecutable helper %q", got)
	}
	if err := os.Chmod(helper, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := bundledTuios(exe); got != helper {
		t.Errorf("helper %q", got)
	}
	t.Setenv("GUIOS_TUIOS", "override")
	if got := findTuios(); got != "override" {
		t.Errorf("ignored override %q", got)
	}
}

func TestMacFinderEnvironment(t *testing.T) {
	old := proto.IsDev
	t.Cleanup(func() { proto.IsDev = old })
	for _, k := range []string{"PATH", "LANG", "SHELL", "MYGO_GHOSTTY_VT"} {
		t.Setenv(k, "")
	}
	exe := "/Users/Test User/Applications/guios.app/Contents/MacOS/guios"
	prepareBundle(exe)
	if os.Getenv("SHELL") != "/bin/zsh" || os.Getenv("LANG") != "en_US.UTF-8" || !strings.Contains(os.Getenv("PATH"), "/usr/bin") {
		t.Fatal("Missing Finder defaults.")
	}
	if os.Getenv("MYGO_GHOSTTY_VT") != "/Users/Test User/Applications/guios.app/Contents/Resources/libghostty-vt.dylib" {
		t.Fatal("Missing terminal library.")
	}
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("PATH", "/custom/bin")
	t.Setenv("LANG", "ja_JP.UTF-8")
	prepareBundle(exe)
	if os.Getenv("SHELL") != "/bin/bash" || os.Getenv("PATH") != "/custom/bin" || os.Getenv("LANG") != "ja_JP.UTF-8" {
		t.Fatal("The app replaced explicit shell settings.")
	}
}

func TestMacUpgrade(t *testing.T) {
	old := proto.IsDev
	t.Cleanup(func() { proto.IsDev = old; xdg.Reload() })
	home := t.TempDir()
	for _, key := range []string{"GUIOS_CONFIG", "GUIOS_HOME", "XDG_CONFIG_HOME", "TUIOS_CONFIG", "MYGO_GHOSTTY_VT"} {
		t.Setenv(key, "")
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(home, "etc"))
	xdg.Reload()
	prepareBundle(filepath.Join(home, "Applications/guios.app/Contents/MacOS/guios"))
	path := filepath.Join(home, ".config/guios/config")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	const legacy = `# Carry this comment forward.
window-theme = light
accent = teal
macos-show-app-icon = dock
sidebar-rows = detailed
font-family = Menlo
font-size = 17
cursor-style = bar
clipboard-read = deny
env = FIRST=one
env = SECOND=two
scrollback-limit = 12
notify-on-done = false
host = lab=lab.invalid color=blue
keybind = cmd+shift+y=session.new
keybind = cmd+shift+k=unknown.action
`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	set := prefs.Load().Settings.Peek()
	if settings.Path() != path || len(settings.Problems()) != 0 || len(set.Shortcuts) != 2 {
		t.Fatalf("Read %s with problems %v", settings.Path(), settings.Problems())
	}
	if err := settings.MigrateShortcuts(&set); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	keys := cfg.Keybindings.GUI["new_session"]
	if len(keys) != 1 || !config.SameKey(config.ResolveMod(keys[0]), "cmd+shift+y") {
		t.Fatalf("New session shortcut %v", keys)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "# Carry this comment forward.") || strings.Contains(string(data), "=session.new") {
		t.Fatalf("Unexpected migrated file %s (%v)", data, err)
	}
	got := prefs.Load().Settings.Peek()
	if got.Appearance != "light" || got.Accent != "teal" || got.AppIcon != "dock" || got.SidebarRows != "detailed" ||
		got.FontFamily != "Menlo" || got.FontSize != 17 || got.Cursor != "bar" || got.Clipboard != "deny" ||
		!slices.Equal(got.Env, []string{"FIRST=one", "SECOND=two"}) || got.Scrollback != 12 || got.NotifyDone ||
		len(got.Hosts) != 1 || got.Hosts[0].Color != "blue" || got.Shortcuts["unknown.action"] == "" {
		t.Fatal("The upgrade lost a setting.")
	}
}
