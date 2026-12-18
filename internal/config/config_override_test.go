package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adrg/xdg"
)

func overrideTestXDG(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(dir, "none"))
	xdg.Reload()
	t.Cleanup(func() { SetConfigOverride("") })
	return dir
}

func TestConfigOverrideNoFlagNoFileWritesNothing(t *testing.T) {
	dir := overrideTestXDG(t)
	cfg, err := LoadExistingUserConfig()
	if err != nil || cfg != nil {
		t.Fatalf("got cfg=%v err=%v, want nil nil", cfg != nil, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tuios", "config.toml")); err == nil {
		t.Fatal("config.toml was written")
	}
}

func TestConfigOverrideFlagSetReadsThatFile(t *testing.T) {
	overrideTestXDG(t)
	p := filepath.Join(t.TempDir(), "mine.toml")
	if err := os.WriteFile(p, []byte("[appearance]\nborder_style = \"double\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	SetConfigOverride(p)
	cfg, err := LoadUserConfig()
	if err != nil || cfg == nil || cfg.Appearance.BorderStyle != "double" {
		t.Fatalf("LoadUserConfig: cfg=%v err=%v", cfg != nil, err)
	}
	cfg, err = LoadExistingUserConfig()
	if err != nil || cfg == nil || cfg.Appearance.BorderStyle != "double" {
		t.Fatalf("LoadExistingUserConfig: cfg=%v err=%v", cfg != nil, err)
	}
}

func TestConfigOverrideFlagSetAndXDGPresentReadsFlag(t *testing.T) {
	dir := overrideTestXDG(t)
	if err := os.MkdirAll(filepath.Join(dir, "tuios"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tuios", "config.toml"), []byte("[appearance]\nborder_style = \"thick\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "mine.toml")
	if err := os.WriteFile(p, []byte("[appearance]\nborder_style = \"double\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	SetConfigOverride(p)
	cfg, err := LoadUserConfig()
	if err != nil || cfg == nil || cfg.Appearance.BorderStyle != "double" {
		t.Fatalf("LoadUserConfig: cfg=%+v err=%v", cfg != nil, err)
	}
	cfg, err = LoadExistingUserConfig()
	if err != nil || cfg == nil || cfg.Appearance.BorderStyle != "double" {
		t.Fatalf("LoadExistingUserConfig: cfg=%v err=%v", cfg != nil, err)
	}
	if got, _ := GetConfigPath(); got != p {
		t.Fatalf("GetConfigPath=%s want %s", got, p)
	}
}

func TestConfigOverrideFlagSetMissingFileWritesNothing(t *testing.T) {
	overrideTestXDG(t)
	p := filepath.Join(t.TempDir(), "missing.toml")
	SetConfigOverride(p)
	cfg, err := LoadExistingUserConfig()
	if err != nil || cfg != nil {
		t.Fatalf("got cfg=%v err=%v", cfg != nil, err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("file written")
	}
}
