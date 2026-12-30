package app

import (
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestProfileTwoFailuresRestoreLastSuccess(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		path := useTempConfig(t)
		const original = "[appearance]\nborder_style = 'thick'\n"
		put := func(text string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}
		put(original)
		cfg, err := config.LoadUserConfig()
		if err != nil {
			t.Fatal(err)
		}
		m := NewOS(OSOptions{UserConfig: cfg})
		a := m.writeProfile(config.ProfileSimple, nil, "")
		b := m.writeProfile(config.ProfileKeyboard, nil, "")
		put(original + "[")
		second := b().(welcomeSavedMsg)
		first := a().(welcomeSavedMsg)
		if first.err == nil || second.err == nil {
			t.Fatal("Both profile choices must fail.")
		}
		put(original)
		if reverse {
			first, second = second, first
		}
		m.handleWelcomeSaved(first)
		m.handleWelcomeSaved(second)
		if cfg.Simple() {
			t.Errorf("The failed choices enabled Simple controls. Reverse = %v.", reverse)
		}
		const external = "profile = 'simple'\n" + original
		put(external)
		cfg.Appearance.BorderStyle = "double"
		write, err := config.RenderUserConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = m.queueSettingsSave(write)(); err != nil {
			t.Fatal(err)
		}
		const want = "profile = 'simple'\n[appearance]\nborder_style = \"double\"\n"
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("A border edit changed the profile. Got %q and %v.", got, err)
		}
	}
}
