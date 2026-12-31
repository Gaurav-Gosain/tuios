package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

func TestPresetPickerShowsSuggestedLeader(t *testing.T) {
	m := newNarrowOS(t, 100, 30)
	m.presetHint = &presetSuggestion{preset: "tmux", leader: "ctrl+a"}
	m.OpenKeybindPresets()
	panel := m.presetPickerPanel()
	pal := theme.UIPtr()
	footer := panel.Footer(pal, 60)
	if len(footer) != 2 || !strings.Contains(ansi.Strip(footer[0]), "ctrl+a") || !strings.Contains(ansi.Strip(footer[1]), "ctrl+a ctrl+t") {
		t.Fatalf("wrong tmux keys in footer %q", footer)
	}
	row := ansi.Strip(panel.Row("tmux", true, pal.Surface, pal, 80))
	if !strings.Contains(row, "ctrl+a then") {
		t.Errorf("wrong tmux leader in %q", row)
	}
}
