package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLatestMotionWinsAfterReverting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	SetConfigOverride(path)
	t.Cleanup(func() { SetConfigOverride("") })
	const src = "[appearance]\nmotion = 'full'\n"
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Appearance.Motion = MotionBasic
	older, err := RenderUserConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Appearance.Motion = MotionFull
	if _, err = SaveUserConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err = older(); err != nil {
		t.Fatal(err)
	}
	got, err := LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got.Appearance.Motion != MotionFull {
		t.Fatalf("older save replaced the latest choice: got %q, want %q", got.Appearance.Motion, MotionFull)
	}
}
