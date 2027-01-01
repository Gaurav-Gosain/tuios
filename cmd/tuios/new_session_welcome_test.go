//go:build !windows && !js

package main

import (
	"errors"
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/adrg/xdg"
	"github.com/charmbracelet/x/xpty"
)

func TestNewSessionKeepsFirstRunForClient(t *testing.T) {
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	xdg.Reload()
	t.Setenv("TERM", "xterm-256color")
	p, err := xpty.NewUnixPty(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = p.Slave()
	t.Cleanup(func() { os.Stdout = stdout; _ = p.Close() })
	old := spawnDaemon
	t.Cleanup(func() { spawnDaemon = old })
	stop := errors.New("stop before the daemon starts")
	spawnDaemon = func() error {
		cfg, err := config.LoadExistingUserConfig()
		if err != nil || cfg == nil || !cfg.FirstRun {
			t.Errorf("the client did not create its first config before the daemon starts: %v", err)
		}
		return stop
	}
	if err := runNewSession("logs"); !errors.Is(err, stop) {
		t.Fatalf("expected a local daemon start, got %v", err)
	}
}
