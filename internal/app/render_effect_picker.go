package app

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	tfx "github.com/Gaurav-Gosain/tuiffects"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const (
	effectPickerInnerWidth  = 58
	effectPickerVisibleRows = 10
	effectPickerDetailRows  = 2
	effectOpeningColumn     = 6
)

var effectPickerHints = []overlay.Hint{
	{Key: "type", Label: "filter"},
	{Key: hintListMove, Label: "preview"},
	{Key: overlay.EnterGlyph, Label: "apply"},
	{Key: "esc", Label: "cancel"},
}

func (m *OS) effectPickerPanel() livePickerPanel {
	items := m.effectPickerItems()
	return livePickerPanel{
		Kind:    "effectpicker",
		Title:   "Screen saver effect",
		Items:   items,
		List:    &m.effectList,
		Width:   effectPickerInnerWidth,
		Visible: effectPickerVisibleRows,
		Hints:   effectPickerHints,
		Empty:   "No matching effects",
		Row:     m.effectRow,
		Footer: func(pal chromekit.Palette, width int) []string {
			return m.effectPickerDetail(items, pal, width)
		},
	}
}

func (m *OS) effectPickerLayout() (width, rows int, hints []overlay.Hint) {
	return m.livePickerLayout(m.effectPickerPanel())
}

func (m *OS) renderEffectPicker() (string, overlay.Geometry, []overlayRowHit) {
	return m.renderLivePicker(m.effectPickerPanel())
}

func (m *OS) effectRow(name string, selected bool, bg color.Color, pal chromekit.Palette, width int) string {
	st := chromekit.RowState{Cursor: selected, Focused: true}
	nameColor := pal.FgDim
	marker := "  "
	if selected {
		nameColor = pal.Fg
		marker = "› "
	}

	band := effectOpeningBandOf(name, &m.Settings)
	timing := effectOpeningWord(band)
	timingColor := pal.FgMute
	if band == effectOpeningLong {
		timingColor = pal.Warning
	}
	timingW := lipgloss.Width(timing)
	if timingW+effectOpeningColumn+8 > width {
		timing, timingW = "", 0
	}

	label := overlay.Truncate(name, max(width-2-timingW-kitColumnGap, 1))
	left := overlay.Style(bg).Foreground(pal.Accent).Bold(true).Render(marker) +
		overlay.Style(bg).Foreground(nameColor).Bold(selected).Render(label)

	right := overlay.Style(bg).Foreground(timingColor).Render(timing)
	gap := max(width-lipgloss.Width(left)-timingW, kitColumnGap)
	return pal.Mark(left+overlay.Style(bg).Render(strings.Repeat(" ", gap))+right, st)
}

func effectOpeningWord(band effectOpeningBand) string {
	switch band {
	case effectOpeningNone:
		return "none"
	case effectOpeningShort:
		return "short"
	case effectOpeningMedium:
		return "medium"
	case effectOpeningLong:
		return "long"
	default:
		return ""
	}
}

func effectOpeningSentence(band effectOpeningBand) string {
	switch band {
	case effectOpeningNone:
		return "The screen stays visible from the start."
	case effectOpeningShort:
		return "The wait is short. The time depends on your screen."
	case effectOpeningMedium:
		return "The wait is medium. The time depends on your screen."
	case effectOpeningLong:
		return "The wait is long. The time depends on your screen."
	default:
		return ""
	}
}

func (m *OS) effectPickerDetail(items []string, pal chromekit.Palette, width int) []string {
	bg := pal.Surface
	if m.effectList.Cursor < 0 || m.effectList.Cursor >= len(items) {
		return blankLines(bg, effectPickerDetailRows+1)
	}
	name := items[m.effectList.Cursor]

	description, status := m.effectDetailText(name)
	lines := describeLines(description, "", width, effectPickerDetailRows, pal)

	style := overlay.Style(bg).Foreground(pal.FgMute).Italic(true)
	if m.effectPreview.resized || effectOpeningBandOf(name, &m.Settings) == effectOpeningLong {
		style = overlay.Style(bg).Foreground(pal.Warning)
	}
	return append(lines, style.Render(overlay.Truncate(status, max(width, 1))))
}

func (m *OS) effectDetailText(name string) (description, status string) {
	if m.effectPreview.resized {
		status = "The screen size changed. The preview stopped."
	}

	if name == config.ScreensaverRandomEffect {
		description = "A different effect runs each time."
		if status == "" {
			status = "tuios picks the effect."
			if running := m.effectPreview.running; running != "" {
				status = "The preview shows " + running + "."
			}
		}
		return description, status
	}

	if d, ok := tfx.Lookup(name); ok {
		description = d.Description
	}
	if status != "" {
		return description, status
	}
	return description, effectOpeningSentence(effectOpeningBandOf(name, &m.Settings))
}

func blankLines(bg color.Color, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = overlay.Style(bg).Render(" ")
	}
	return out
}
