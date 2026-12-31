package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestClickOnConfiguredMachineOpensItsSettings(t *testing.T) {
	m := searchOS(t)
	m.UserConfig.Hosts = map[string]config.HostConfig{"build": {Addr: "buildbox"}}
	focusSetting(t, m, "Hosts", "build")
	m.renderSettingsHit()
	h := m.settingsHit()
	for i, row := range h.Rows {
		if row.Idx != m.SettingsCursor() {
			continue
		}
		x, y := rowCenter(h, i)
		m.OverlayMouseClick(x, y, false)
		if m.SettingsEditActive() || m.settingsPagePath() != "build" {
			t.Fatal("The click did not open the machine settings.")
		}
		m.SettingsBack()
		focusSetting(t, m, "Behavior", "Preferred shell")
		m.overlayRowClick("settings", overlayRowHit{Idx: m.SettingsCursor()}, 0, 0)
		if !m.SettingsEditActive() {
			t.Fatal("A text setting no longer opens for editing.")
		}
		return
	}
	t.Fatal("The machine row is missing.")
}
