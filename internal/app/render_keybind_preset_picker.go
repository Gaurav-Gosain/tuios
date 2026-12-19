package app

import (
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const presetPickerWidth = 64

var presetPickerHints = []overlay.Hint{
	{Key: hintListMoveLetters, Label: "move"},
	{Key: overlay.EnterGlyph, Label: "use"},
	{Key: "esc", Label: "cancel"},
}

func (m *OS) presetPickerLayout() (width, rows int, hints []overlay.Hint) {
	return m.livePickerLayout(m.presetPickerPanel())
}

func (m *OS) renderPresetPicker() (string, overlay.Geometry, []overlayRowHit) {
	return m.renderLivePicker(m.presetPickerPanel())
}

func (m *OS) presetPickerPanel() livePickerPanel {
	p := &m.presetPicker
	names := config.Presets()
	current := m.currentPreset()
	return livePickerPanel{
		Kind:    "presetpicker",
		Title:   "Keybind preset",
		Items:   names,
		List:    &p.list,
		Width:   presetPickerWidth,
		Visible: len(names),
		Hints:   presetPickerHints,
		Empty:   "No presets",
		Row: func(name string, selected bool, bg color.Color, pal chromekit.Palette, width int) string {
			st := chromekit.RowState{Cursor: selected, Focused: true}
			var about config.PresetAbout
			var leader string
			if i := slices.Index(names, name); i >= 0 && i < len(p.about) {
				about, leader = p.about[i], p.leaders[i]
			}
			samples := about.Samples
			marker := "  "
			if selected {
				marker = "› "
			}
			label := name
			if name == current {
				label += " (in use)"
			}
			left := overlay.Truncate(label, 15) + strings.Repeat(" ", max(15-lipgloss.Width(label), 1)) +
				overlay.Truncate(about.Summary, 22)
			line := marker + left
			sample := leader + " then " + strings.Join(samples, ", ")
			gap := width - lipgloss.Width(line) - lipgloss.Width(sample)
			if gap < 2 {
				sample, gap = "", max(width-lipgloss.Width(line), 0)
			}
			text := overlay.Style(bg).Foreground(pal.Fg).Bold(selected).Render(line) +
				overlay.Style(bg).Render(strings.Repeat(" ", gap)) +
				overlay.Style(bg).Foreground(pal.FgDim).Render(sample)
			return pal.Mark(text, st)
		},
		Footer: func(pal chromekit.Palette, width int) []string {
			bg := pal.Surface
			dim := overlay.Style(bg).Foreground(pal.FgDim)
			if p.list.Cursor < 0 || p.list.Cursor >= len(names) {
				return nil
			}
			name := names[p.list.Cursor]
			loses := "Your shell loses: nothing new."
			if keys := p.loses[name]; len(keys) > 0 {
				loses = "Your shell loses: " + strings.Join(keys, ", ") + "."
			}
			menu := ""
			if name != config.PresetTuios && p.list.Cursor < len(p.leaders) {
				menu = p.leaders[p.list.Cursor] + " ctrl+t opens the tuios keys " + name + " moved."
			}
			return []string{
				dim.Render(overlay.Truncate(loses, width)),
				dim.Render(overlay.Truncate(menu, width)),
			}
		},
	}
}
