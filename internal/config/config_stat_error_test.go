package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExistingConfigReportsSymlinkLoop(t *testing.T) {
	p := filepath.Join(t.TempDir(), "loop.toml")
	if err := os.Symlink(p, p); err != nil {
		t.Skip(err)
	}
	old := configPathOverride.Load()
	defer configPathOverride.Store(old)
	SetConfigOverride(p)
	if _, err := LoadExistingUserConfig(); err == nil {
		t.Error("a symlink loop was reported as a missing config")
	}
	SetConfigOverride(p + ".missing")
	if cfg, err := LoadExistingUserConfig(); err != nil || cfg != nil {
		t.Fatalf("missing file: %v %v", cfg, err)
	}
}
