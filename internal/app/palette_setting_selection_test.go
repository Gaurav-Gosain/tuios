package app

import "testing"

func TestPaletteFindsSettingWhenApplyMoves(t *testing.T) {
	m := searchOS(t)
	m.OpenSettingsAt("Daemon")
	m.configApplyPending = true
	m.CloseSettings()
	for _, pendingAtOpen := range []bool{true, false} {
		m.configApplyPending = pendingAtOpen
		got := FilterCommandPalette(getSettingPaletteItems(m), "settings: agent features")
		if len(got) == 0 || got[0].Name != "Agent features" {
			t.Fatal("The palette did not find Agent features.")
		}
		m.configApplyPending = true
		got[0].Run(m)
		item, ok := m.settingsSelectedItem()
		if !m.ShowSettings || !ok || item.Path != "agents.enabled" {
			t.Fatalf("The palette opened the wrong row at %d.", m.SettingsCursor())
		}
		m.CloseSettings()
	}
}
