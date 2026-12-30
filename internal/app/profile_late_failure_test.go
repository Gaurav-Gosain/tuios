package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestProfileAuditLateFailure(t *testing.T) {
	for _, when := range []string{"early", "queued", "delayed"} {
		t.Run(when, func(t *testing.T) {
			path := useTempConfig(t)
			other := filepath.Join(filepath.Dir(path), "shared.toml")
			const main = "include = ['shared.toml']\n# main\n[appearance]\nfocus_follows_mouse = false\n"
			const shared = "# shared\n[appearance]\nborder_style = 'thick'\n"
			const written = "# shared\n[appearance]\nborder_style = \"double\"\n"
			const edited = "# shared\n[appearance]\nborder_style = 'rounded' # newer\n"
			put := func(name, data string) {
				t.Helper()
				if err := os.WriteFile(name, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(step, a, b string) {
				t.Helper()
				for _, pair := range [][2]string{{path, a}, {other, b}} {
					got, err := os.ReadFile(pair[0])
					if err != nil {
						t.Fatal(err)
					}
					t.Logf("%s %s = %q", step, filepath.Base(pair[0]), got)
					if string(got) != pair[1] {
						t.Errorf("%s %s wants %q", step, filepath.Base(pair[0]), pair[1])
					}
				}
			}
			put(path, main)
			put(other, shared)
			check("initial", main, shared)
			cfg, err := config.LoadUserConfig()
			if err != nil {
				t.Fatal(err)
			}
			m := NewOS(OSOptions{UserConfig: cfg})
			save := m.writeProfile(config.ProfileSimple, nil, "")
			put(path, main+"[")
			failed := save().(welcomeSavedMsg)
			if failed.err == nil || failed.wrote {
				t.Fatal("The invalid file did not stop the profile save.")
			}
			check("failed", main+"[", shared)
			put(path, main)
			check("repaired", main, shared)
			queue := func() func() (config.WriteNote, error) {
				t.Helper()
				fn, err := config.RenderUserConfig(cfg)
				if err != nil {
					t.Fatal(err)
				}
				return m.queueSettingsSave(fn)
			}
			if when == "early" {
				m.handleWelcomeSaved(failed)
			}
			cfg.Appearance.BorderStyle = "double"
			border := queue()
			if when == "queued" {
				m.handleWelcomeSaved(failed)
			}
			if _, err := border(); err != nil {
				t.Fatal(err)
			}
			check("saved", main, written)
			put(other, edited)
			if when == "delayed" {
				m.handleWelcomeSaved(failed)
			}
			check("external", main, edited)
			if cfg.Simple() {
				t.Error("The failed choice stayed active.")
			}
			*cfg.Appearance.FocusFollowsMouse = true
			if _, err := queue()(); err != nil {
				t.Fatal(err)
			}
			m.settingsSaves.flush()
			check("final", strings.Replace(main, "false", "true", 1), edited)
		})
	}
}
