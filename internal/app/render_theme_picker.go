package app

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const (
	themePickerInnerWidth  = 52
	themePickerVisibleRows = 10
)

var themePickerHints = []overlay.Hint{
	{Key: "type", Label: "filter"},
	{Key: hintListMove, Label: "preview"},
	{Key: overlay.EnterGlyph, Label: "apply"},
	{Key: "esc", Label: "cancel"},
}

var themePickerCommands = []overlay.Hint{
	{Key: "^e", Label: "edit"},
	{Key: "^o", Label: "new"},
	{Key: "^f", Label: "dark/light"},
	{Key: "^r", Label: "shuffle", Priority: overlay.HintOptional},
	{Key: "^y", Label: "copy id", Priority: overlay.HintOptional},
	{Key: "^d", Label: "delete"},
}

var themePickerServedHints = []overlay.Hint{
	{Key: "type", Label: "filter"},
	{Key: hintListMove, Label: "move"},
	{Key: overlay.EnterGlyph, Label: "apply"},
	{Key: "esc", Label: "cancel"},
}

func (m *OS) themePickerLayout() (width, rows int, hints []overlay.Hint) {
	return m.livePickerLayout(m.themePickerPanel())
}

func (m *OS) renderThemePicker() (string, overlay.Geometry, []overlayRowHit) {
	return m.renderLivePicker(m.themePickerPanel())
}

func (m *OS) themePickerPanel() livePickerPanel {
	items := m.themePickerItems()
	title := "Theme"
	if m.ThemePickerShade != themeShadeAll {
		title += " · " + themeShadeNames[m.ThemePickerShade]
	}
	hints := themePickerHints
	if !m.previewsLive() {
		hints = themePickerServedHints
	}
	return livePickerPanel{
		Kind:    "themepicker",
		Title:   title,
		Items:   items,
		List:    &m.themeList,
		Width:   themePickerInnerWidth,
		Visible: themePickerVisibleRows,
		Hints:   hints,
		Empty:   "No matching themes",
		Row:     m.themeRow,
		Footer: func(pal chromekit.Palette, width int) []string {
			bg := pal.Surface
			count := overlay.PlainText(bg, " ")
			if len(items) > themePickerVisibleRows {
				info := lipgloss.Sprintf("%d of %d themes", m.themeList.Cursor+1, len(items))
				count = overlay.ColorStyle(bg, pal.FgMute).Italic(true).Render(info)
			}
			if id := m.ThemePickerDelete; id != "" {
				q := "Delete " + id + "? Press y to delete."
				if _, edited := theme.ThemeFileOf(id); edited {
					q = "Remove your edit of " + id + "? Press y to remove."
				}
				count = overlay.Text(bg, pal.Warning, overlay.Truncate(q, max(width, 1)))
			}
			if id := m.ThemePickerPair; id != "" {
				q := "Use " + id + " as: d dark, l light, b both"
				count = overlay.Text(bg, pal.Accent, overlay.Truncate(q, max(width, 1)))
			}
			commands := themePickerCommands
			if !m.previewsLive() || m.ConfigReadOnly {
				commands = commands[:len(commands)-1]
			}
			strip, _ := overlay.FitHintStrip(commands, width, bg, pal)
			lines := []string{count, strip}
			if m.previewsLive() || m.themeList.Cursor < 0 || m.themeList.Cursor >= len(items) {
				return lines
			}
			return append([]string{themeSpecimen(items[m.themeList.Cursor], width, pal)}, lines...)
		},
	}
}

func (m *OS) themeRow(id string, selected bool, bg color.Color, pal chromekit.Palette, width int) string {
	st := chromekit.RowState{Cursor: selected, Focused: true}
	nameColor := pal.FgDim
	marker := "  "
	if selected {
		nameColor = pal.Fg
		marker = "› "
	}

	swatch := themeSwatchStrip(id, bg)
	swatchW := lipgloss.Width(swatch)
	if swatchW+8 > width {
		swatch, swatchW = "", 0
	}

	label := id
	switch yours, edited := theme.ThemeFileOf(id); {
	case edited:
		label += " (edited)"
	case yours:
		label += " (yours)"
	}
	name := overlay.Truncate(label, max(width-2-swatchW-kitColumnGap, 1))
	left := overlay.BoldText(bg, pal.Accent, true, marker) +
		overlay.BoldText(bg, nameColor, selected, name)

	gap := max(width-lipgloss.Width(left)-swatchW, kitColumnGap)
	return pal.Mark(left+overlay.PlainText(bg, strings.Repeat(" ", gap)), st) + swatch
}

func themeSwatchStrip(id string, bg color.Color) string {
	colors := theme.ThemeSwatch(id)
	var b strings.Builder
	for _, c := range colors {
		b.WriteString(lipgloss.NewStyle().Background(c).Render("  "))
	}
	return b.String() + overlay.PlainText(bg, " ")
}

var themeSpecimenText = [...]struct {
	text string
	slot int
}{{"$ ", -1}, {"ls ", 12}, {"main ", 10}, {"ok ", 2}, {"warn ", 3}, {"error", 1}}

func themeSpecimen(id string, width int, pal chromekit.Palette) string {
	slots, fg, bg, _, ok := theme.Colors(id)
	if !ok {
		return overlay.Text(pal.Surface, pal.FgDim,
			overlay.Truncate("  Your terminal's own colours", width))
	}
	var b strings.Builder
	b.WriteString(overlay.PlainText(pal.Surface, "  "))
	used := 2
	for _, w := range themeSpecimenText {
		ink := fg
		if w.slot >= 0 {
			ink = slots[w.slot]
		}
		b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(ink).Render(w.text))
		used += len(w.text)
	}
	if used > width {
		return overlay.PlainText(pal.Surface, strings.Repeat(" ", width))
	}
	return b.String() + overlay.PlainText(pal.Surface, strings.Repeat(" ", width-used))
}
