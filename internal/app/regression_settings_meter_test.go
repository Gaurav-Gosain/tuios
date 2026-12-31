package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/charmbracelet/x/ansi"
)

func TestZoomMeterArrowsMatchTheDrawnCells(t *testing.T) {
	m := numberRowOS(t, "appearance.zoom_size")
	m.setOption("appearance.zoom_size", "80")
	content, _, rows := m.renderSettings()
	lines := strings.Split(kitPlain(m, "settings", content), "\n")
	for _, row := range rows {
		if row.Idx != m.SettingsCursor() {
			continue
		}
		y := row.Rect.Y0
		line := lines[y]
		start := strings.LastIndex(line, chromekit.ArrowLeft()+" ")
		end := strings.LastIndex(line, chromekit.ArrowRight())
		if start < 0 || end <= start {
			t.Fatalf("The arrows are missing from %q.", line)
		}
		x1, x2 := ansi.StringWidth(line[:start]), ansi.StringWidth(line[:end])
		m.overlayRowClick("settings", row, x1, y)
		if m.SettingsEditActive() || m.optionInt("appearance.zoom_size") != 79 {
			t.Fatal("The left arrow did not reduce the zoom size.")
		}
		m.overlayRowClick("settings", row, x2, y)
		if m.SettingsEditActive() || m.optionInt("appearance.zoom_size") != 80 {
			t.Fatal("The right arrow did not restore the zoom size.")
		}
		return
	}
	t.Fatal("The zoom row is missing.")
}
