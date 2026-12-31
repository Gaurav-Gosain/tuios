package app

import (
	"fmt"
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const layoutPickerWidth = 58

func (m *OS) renderLayoutPicker() (string, overlay.Geometry, []overlayRowHit) {
	if m.LayoutPickerMode == "save" {
		pal := m.overlayUI()
		bg := pal.Surface
		width := m.panelWidth(layoutPickerWidth)
		before, at, after := m.layoutSaveName.Parts()
		input := overlay.BoldText(bg, pal.AccentBright, true, "Name  ") +
			overlay.FieldLine(before, at, after, max(width-6, 1), bg, pal.Fg)
		hints := []overlay.Hint{{Key: overlay.EnterGlyph, Label: "save"}, {Key: "esc", Label: "cancel"}}
		content, geo := m.kitLinesPanel("layout", "Save layout", width, []string{input}, hints, "")
		return content, geo, nil
	}

	filtered := m.layoutPickerRows()
	empty := "No saved layouts. Use Save layout first."
	if m.LayoutPickerLoading {
		empty = "Reading the layouts..."
	} else if m.layoutList.Query.String() != "" {
		empty = "No layout matches"
	}
	m.layoutList.Fit(len(filtered), listOverlayRows)

	hints := listRowHints(len(filtered), m.layoutList.Query.String(),
		overlay.Hint{Key: overlay.EnterGlyph, Label: "apply"},
		overlay.Hint{Key: "ctrl+d", Label: "delete"},
	)
	return m.renderListOverlay(&listOverlay{
		Kind:       "layout",
		Title:      "Load layout",
		Width:      layoutPickerWidth,
		MaxVisible: 10,
		Search:     true,
		QueryParts: layoutPicker().parts(m),
		Count:      len(filtered),
		Selected:   m.layoutList.Cursor,
		Scroll:     &m.layoutList.Scroll,
		EmptyMsg:   empty,
		Hints:      hints,
		RenderRow: func(i int, selected bool, rowBg color.Color, pal *chromekit.Palette, width int) string {
			item := filtered[i]
			detail := fmt.Sprintf("%d windows", len(item.Windows))
			if item.AutoTiling {
				detail += " · tiling"
			}
			if width-lipgloss.Width(detail)-6 < 12 {
				detail = fmt.Sprintf("%d", len(item.Windows))
			}
			labelColor := pal.FgDim
			if selected {
				labelColor = pal.Fg
			}
			name := overlay.Truncate(item.Name, max(width-lipgloss.Width(detail)-6, 1))
			return listRowLine(width, listRowMarker(selected), name, detail, labelColor, pal.FgMute, selected, rowBg, pal)
		},
	})
}
