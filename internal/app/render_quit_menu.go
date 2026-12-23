package app

import (
	"image/color"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const quitMenuInnerWidth = 38

func (m *OS) renderQuitMenu() (string, overlay.Geometry, []overlayRowHit) {
	items := m.QuitMenuItems
	title := "Quit TUIOS"
	if m.IsDaemonSession && m.SessionName != "" {
		title = "Session: " + printableTitle(m.SessionName)
	}
	return m.renderListOverlay(listOverlay{
		Kind:       "quit",
		Title:      title,
		Width:      quitMenuInnerWidth,
		MaxVisible: max(len(items), 1),
		Count:      len(items),
		Selected:   m.quitList.Cursor,
		Scroll:     &m.quitList.Scroll,
		EmptyMsg:   "Nothing to quit",
		Hints: []overlay.Hint{
			{Key: overlay.EnterGlyph, Label: "choose"},
			{Key: "q", Label: "default"},
			{Key: "esc", Label: "cancel"},
		},
		RenderRow: func(i int, selected bool, rowBg color.Color, pal chromekit.Palette, width int) string {
			it := items[i]
			labelColor := pal.Fg
			switch {
			case it.Warn:
				labelColor = pal.Warn
			case !selected:
				labelColor = pal.FgDim
			}
			return listRowLine(width, listRowMarker(selected), it.Label, it.Key,
				labelColor, pal.FgMute, selected, rowBg, pal)
		},
	})
}
