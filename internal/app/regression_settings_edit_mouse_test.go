package app

import "testing"

func TestSettingsKeepsTheEditedRowDuringMouseInput(t *testing.T) {
	m := numberRowOS(t, "appearance.zoom_size")
	m.setOption("appearance.zoom_peek_columns", "5")
	start := m.SettingsCursor()
	m.SettingsBeginEdit()
	m.SettingsEditClear()
	m.SettingsEditAppend("80")
	m.renderSettingsHit()
	h := m.settingsHit()
	for i, row := range h.Rows {
		if row.Idx != start+1 {
			continue
		}
		if m.settingsCurrentItems()[row.Idx].Path != "appearance.zoom_peek_columns" {
			t.Fatal("The two zoom settings are no longer adjacent.")
		}
		x, y := rowCenter(h, i)
		m.OverlayMouseMotion(x, y)
		if m.SettingsCursor() != start {
			t.Fatal("Moving the pointer changed the edited row.")
		}
		m.OverlayMouseWheel(x, y, false)
		if m.SettingsCursor() != start {
			t.Fatal("The wheel changed the edited row.")
		}
		m.OverlayMouseClick(x, y, false)
		if m.SettingsCursor() != start {
			t.Fatal("A click changed the edited row.")
		}
		m.SettingsEditCommit()
		if m.optionInt("appearance.zoom_size") != 80 || m.optionInt("appearance.zoom_peek_columns") != 5 {
			t.Fatal("The edit went to the wrong setting.")
		}
		m.OverlayMouseMotion(x, y)
		if m.SettingsCursor() != start+1 {
			t.Fatal("The pointer still cannot select a row after the edit.")
		}
		return
	}
	t.Fatal("The next zoom setting is missing.")
}
