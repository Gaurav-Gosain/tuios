package app

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const portsPickerWidth = 72

const portsColumn = 24

func (m *OS) renderPortsPicker() (string, overlay.Geometry, []overlayRowHit) {
	rows := m.portsRows()
	m.ports.list.Fit(len(rows), listOverlayRows)
	empty := "No forwards"
	if m.ports.list.Query.String() != "" {
		empty = "No forward matches"
	}
	return m.renderListOverlay(listOverlay{
		Title:      "Ports",
		Width:      portsPickerWidth,
		MaxVisible: 10,
		Search:     true,
		SearchLine: func(width int) string { return portsPicker().searchLine(m, width) },
		Count:      len(rows),
		Selected:   m.ports.list.Cursor,
		Scroll:     &m.ports.list.Scroll,
		EmptyMsg:   empty,
		Pending:    m.ports.loading && len(rows) == 0,
		Hints: []overlay.Hint{
			{Key: overlay.EnterGlyph, Label: "open or add"},
			{Key: "ctrl+d", Label: "stop"},
			{Key: "esc", Label: "close"},
		},
		DetailFor: func(width int) []string {
			hint := m.portsHint()
			if hint == "" {
				return nil
			}
			return wrapPlain(hint, max(width, 1))
		},
		RenderRow: func(i int, selected bool, rowBg color.Color, pal chromekit.Palette, width int) string {
			r := rows[i]
			nameFg := pal.FgDim
			if selected {
				nameFg = pal.Fg
			}
			if r.kind == portAdd {
				detail := ""
				if r.problem != "" {
					nameFg = pal.FgMute
					detail = "can not add"
				}
				label := overlay.Truncate(m.portAddLabel(r), max(width-lipgloss.Width(detail)-6, 1))
				return listRowLine(width, listRowMarker(selected), label, detail, nameFg, pal.FgMute, selected && r.problem == "", rowBg, pal)
			}
			far := m.portLabel(r)
			if pad := portsColumn - lipgloss.Width(far); pad > 0 {
				far += strings.Repeat(" ", pad)
			} else {
				far += " "
			}
			label := far + "localhost:" + strconv.Itoa(r.local)
			owner := overlay.Truncate(m.portOwner(r), max(width-lipgloss.Width(label)-6, 1))
			return listRowLine(width, listRowMarker(selected), label, owner, nameFg, pal.FgMute, selected, rowBg, pal)
		},
	})
}
