package config

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/adrg/xdg"
)

func TestFirstConfigWarning(t *testing.T) {
	for err, fix := range map[error]string{syscall.ENOSPC: "Free disk space", os.ErrPermission: "XDG_CONFIG_HOME"} {
		if got := firstConfigWarning(&os.PathError{Op: "write", Path: "config.toml", Err: err}); !strings.Contains(got, fix) {
			t.Errorf("%v: %s", err, got)
		}
	}
}

func TestFirstConfigReadOnlyHome(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only folders")
	}
	t.Cleanup(xdg.Reload)
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	xdg.Reload()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o700) }()
	cfg, err := createDefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.FirstRun || !strings.Contains(strings.Join(cfg.LoadWarnings, " "), "XDG_CONFIG_HOME") {
		t.Fatalf("first run: %v, warnings: %v", cfg.FirstRun, cfg.LoadWarnings)
	}
	if _, err := os.Stat(filepath.Join(dir, "tuios")); !os.IsNotExist(err) {
		t.Fatalf("unexpected config folder: %v", err)
	}
}
