package app

import (
	"os"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestProfileRetryKeepsPendingChange(t *testing.T) {
	path := useTempConfig(t)
	const original = "[appearance]\nborder_style = 'thick'\n"
	put := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(original)
	cfg, err := config.LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	m := NewOS(OSOptions{UserConfig: cfg})
	cfg.Appearance.BorderStyle = "double"
	put(original + "[")
	write, err := config.RenderUserConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.queueSettingsSave(write)()
	if err == nil {
		t.Fatal("The first save must fail")
	}
	config.RewindSave(cfg, err)
	first := m.writeProfile(config.ProfileSimple, nil, "")
	fail := first().(welcomeSavedMsg)
	if fail.err == nil {
		t.Fatal("Expected an error")
	}
	put(original)
	retry := m.writeProfile(config.ProfileSimple, nil, "")
	m.handleWelcomeSaved(fail)
	if msg := retry().(welcomeSavedMsg); msg.err != nil {
		t.Fatal(msg.err)
	}
	if _, err := config.SaveUserConfig(cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "double") {
		t.Errorf("The retry lost the border change: %q, %v", data, err)
	}
}
