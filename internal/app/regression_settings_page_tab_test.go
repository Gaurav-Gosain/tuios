package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestSettingsTabClickLeavesTheHostPage(t *testing.T) {
	m := searchOS(t)
	m.UserConfig.Hosts = map[string]config.HostConfig{"build": {Addr: "buildbox"}}
	focusSetting(t, m, "Hosts", "build")
	m.SettingsActivate()
	if m.settingsPagePath() != "build" {
		t.Fatal("The machine settings did not open.")
	}
	m.renderSettingsHit()
	h := m.settingsHit()
	for i, r := range h.Geo.Tabs {
		if i == m.SettingsCategory || r.Empty() {
			continue
		}
		m.OverlayMouseClick(h.OriginX+r.X0, h.OriginY+r.Y0, false)
		if m.SettingsCategory != i || len(m.settingsPages) != 0 || m.SettingsCursor() != 0 {
			t.Fatal("The machine settings stayed open under another tab.")
		}
		return
	}
	t.Fatal("No other tab is visible.")
}
