package app

import (
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFailedSimpleChoiceDoesNotReachLaterSave(t *testing.T) {
	for _, newer := range []bool{false, true} {
		path := useTempConfig(t)
		put := func(data string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		const original = "[appearance]\ndockbar_position = 'top'\nborder_style = 'thick'\n"
		put(original)
		cfg, err := config.LoadUserConfig()
		if err != nil {
			t.Fatal(err)
		}
		m := NewOS(OSOptions{UserConfig: cfg})
		save := m.writeProfile(config.ProfileSimple, nil, "")
		put(original + "[")
		failed := save().(welcomeSavedMsg)
		if failed.err == nil || failed.wrote {
			t.Fatal("The invalid file did not stop the save.")
		}
		put(original)
		if newer {
			for _, profile := range []string{config.ProfileKeyboard, config.ProfileSimple} {
				if msg := m.writeProfile(profile, nil, "")().(welcomeSavedMsg); msg.err != nil {
					t.Fatal(msg.err)
				}
			}
		}
		m.handleWelcomeSaved(failed)
		if cfg.Simple() != newer {
			t.Errorf("The failed choice changed a later save. Newer choice present = %v.", newer)
		}
		cfg.Appearance.BorderStyle = "double"
		write, err := config.RenderUserConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = m.queueSettingsSave(write)(); err != nil {
			t.Fatal(err)
		}
		want := "[appearance]\ndockbar_position = 'top'\nborder_style = \"double\"\n"
		if newer {
			want = "profile = \"simple\"\n\n" + want
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("Newer choice present = %v. Got %q, error %v.", newer, got, err)
		}
	}
}
