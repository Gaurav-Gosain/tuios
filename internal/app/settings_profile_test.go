package app

import (
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestSimpleControlsArrows(t *testing.T) {
	path := useTempConfig(t)
	if err := os.WriteFile(path, []byte("profile = \"simple\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	load := func() *config.UserConfig {
		t.Helper()
		cfg, err := config.LoadUserConfig()
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	for _, dir := range []int{1, -1} {
		m := NewOS(OSOptions{UserConfig: load()})
		m.OpenSettings()
		m.SettingsSearchStart("Simple controls")
		msg := runSaveCmd(t, m.SettingsAdjust(dir))
		if dir < 0 {
			check, ok := msg.(simpleOverridesMsg)
			if !ok || check.err != nil {
				t.Fatalf("turning Simple controls on skipped the check for overrides: %v", msg)
			}
			msg = runSaveCmd(t, m.handleSimpleOverrides(check))
		}
		if saved, ok := msg.(welcomeSavedMsg); !ok || saved.err != nil {
			t.Fatalf("arrow %d did not save the profile: %v", dir, msg)
		}
		if got, want := load().Simple(), dir < 0; got != want {
			t.Fatalf("after arrow %d, Simple controls = %v, want %v", dir, got, want)
		}
	}
}
