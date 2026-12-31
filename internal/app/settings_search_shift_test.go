package app

import (
	"slices"
	"testing"
)

func TestSearchTracksAgentSettingsAcrossChanges(t *testing.T) {
	m := searchOS(t)
	items, _ := searchFor(m, "agent")
	has := func(label string) bool {
		return slices.ContainsFunc(items, func(row settingItem) bool { return row.Label == label })
	}
	i := slices.IndexFunc(items, func(row settingItem) bool { return row.Path == "agents.enabled" })
	if i < 0 || !has("Agent row") {
		t.Fatal("The agent settings are missing.")
	}
	m.settingsList.Cursor = i
	m.UserConfig.Agents.Enabled = new(false)
	items = m.settingsCurrentItems()
	if has("Sections") || has("Agent row") {
		t.Fatal("A hidden result was retained or replaced by a different setting.")
	}
	if item, ok := m.settingsSelectedItem(); !ok || item.Path != "agents.enabled" {
		t.Fatal("The selection left Agent features.")
	}
	m.UserConfig.Agents.Enabled = new(true)
	items = m.settingsCurrentItems()
	if !has("Agent row") {
		t.Fatal("Agent row did not return.")
	}
}
