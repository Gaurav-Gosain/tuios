package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/prefs"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestMain isolates the whole test binary from the developer's own XDG
// directories. The terminal library that mygo already downloaded stays in
// reach, so that no run downloads it again.
func TestMain(m *testing.M) {
	kept, _ := os.UserCacheDir()
	os.Exit(testutil.RunIsolated(m, func(dir string) {
		linkNatives(dir, filepath.Join(kept, "mygo", "natives"))
		if err := terminal.Load(); err != nil {
			fmt.Fprintf(os.Stderr, "the terminal library did not load: %v\n", err)
		}
	}))
}

func linkNatives(dir, natives string) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return
	}
	mygo := filepath.Join(cache, "mygo")
	_ = os.MkdirAll(mygo, 0o755)
	if _, err := os.Stat(natives); err == nil {
		_ = os.Symlink(natives, filepath.Join(mygo, "natives"))
	}
	if home := filepath.Join(dir, ".cache", "mygo"); home != mygo {
		_ = os.MkdirAll(filepath.Dir(home), 0o755)
		_ = os.Symlink(mygo, home)
	}
}

func testPrefs() *prefs.Prefs {
	set := settings.Default()
	set.FontFamily = "JetBrainsMono Nerd Font Mono"
	set.NotifyWaiting = true
	set.NotifyDone = true
	set.NotifyFailed = true
	return &prefs.Prefs{
		Settings:   ui.NewSignalFunc(set, func(a, b settings.Settings) bool { return false }),
		TuiosTheme: ui.NewSignal([2]string{"", ""}),
		Dock:       ui.NewSignalFunc(config.DockConfig{}, func(a, b config.DockConfig) bool { return false }),
	}
}

func newCommandTestApp(t *testing.T, localName string) *app {
	t.Helper()
	a := newApp(appOptions{
		Prefs:     testPrefs(),
		Config:    config.DefaultConfig(),
		LocalName: localName,
		Quit:      func() {},
	})
	t.Cleanup(func() {
		a.Detach()
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
		slot.Register(slot.TML, nil)
	})
	return a
}
