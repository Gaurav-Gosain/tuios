package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestSettingsApplyRowKeepsTheSelectedSetting(t *testing.T) {
	m := searchOS(t)
	focusSetting(t, m, "Advanced", "Zoom size")
	check := func(when string) {
		t.Helper()
		item, ok := m.settingsSelectedItem()
		if !ok {
			t.Fatalf("%s left no setting selected.", when)
		}
		if item.Path != "appearance.zoom_size" {
			t.Fatalf("%s selected %q.", when, item.Path)
		}
	}
	const path = "agents.mail.archive"
	if !m.writeFileKey(path, func(cfg *config.UserConfig) error { return config.SetFileKeyText(cfg, path, "false") }) || !m.configApplyPending {
		t.Fatal("The Apply row is missing.")
	}
	check("Adding Apply")
	searchFor(m, "appearance.zoom_size")
	check("Search")
	m.SettingsSearchJump()
	check("Leaving search")
	m.SetInboxVerbCaller(func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	}, nil)
	reply := m.applyConfigCmd()().(ConfigAppliedMsg)
	m.SettingsBeginEdit()
	m.SettingsEditClear()
	m.SettingsEditAppend("80")
	m.handleConfigApplied(reply)
	if m.configApplyPending {
		t.Fatal("The Apply row stayed on screen.")
	}
	check("Removing Apply")
	m.ConfigReadOnly = true
	m.SettingsEditCommit()
	if m.optionInt("appearance.zoom_size") != 80 || m.optionInt("appearance.zoom_peek_columns") != config.ZoomPeekColumnsDefault {
		t.Fatal("The value went to another setting.")
	}
}
