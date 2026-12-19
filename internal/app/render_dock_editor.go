package app

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const (
	dockEditorInnerWidth  = 46
	dockEditorVisibleRows = 14
)

var dockEditorHints = []overlay.Hint{
	{Key: hintListMoveLetters, Label: "select"},
	{Key: "⇧↑↓", Label: "move"},
	{Key: overlay.EnterGlyph, Label: "add/remove"},
	{Key: "r", Label: "reset"},
	{Key: "u", Label: "undo"},
	{Key: "esc", Label: "close"},
}

var dockSideLabels = map[string]string{
	"left":            "Left",
	"center":          "Center",
	"right":           "Right",
	dockAvailableSide: "Not on the bar",
}

func (m *OS) dockEditorOverlay(rows []dockEditorRow) listOverlay {
	title := "Dock layout"
	if m.ConfigReadOnly {
		title = "Dock layout (this session only)"
	}
	pal := m.overlayUI()
	return listOverlay{
		Kind:         "dockeditor",
		Title:        title,
		Width:        dockEditorInnerWidth,
		MaxVisible:   dockEditorVisibleRows,
		Count:        len(rows),
		Selected:     m.dockList.Cursor,
		Scroll:       &m.dockList.Scroll,
		Hints:        dockEditorHints,
		HidePosition: true,
		RenderRow: func(i int, selected bool, bg color.Color, pal chromekit.Palette, width int) string {
			return m.dockEditorLine(rows[i], selected, bg, pal, width)
		},
		DetailFor: func(width int) []string {
			return describeLines(m.dockEditorDetail(rows), "", width, 1, pal)
		},
		DetailStyled: true,
	}
}

func (m *OS) dockEditorLayout() (width, rows int, hints []overlay.Hint) {
	return m.listOverlayLayout(m.dockEditorOverlay(m.dockEditorRows()))
}

func (m *OS) renderDockEditor() (string, overlay.Geometry, []overlayRowHit) {
	rows := m.dockEditorRows()
	cfg := m.dockEditorOverlay(rows)
	_, visible, _ := m.listOverlayLayout(cfg)
	m.dockList.Fit(len(rows), visible)
	cfg.Selected = m.dockList.Cursor
	content, geo, hits := m.renderListOverlay(cfg)
	return content, geo, editorRowHits(hits, func(i int) bool { return rows[i].Kind == dockRowHeader })
}

func editorRowHits(hits []overlayRowHit, header func(i int) bool) []overlayRowHit {
	out := hits[:0]
	for _, h := range hits {
		if !header(h.Idx) {
			out = append(out, h)
		}
	}
	return out
}

func (m *OS) dockEditorLine(row dockEditorRow, selected bool, bg color.Color, pal chromekit.Palette, width int) string {
	switch row.Kind {
	case dockRowHeader:
		return editorHeaderRow(dockSideLabels[row.Side], m.Settings.GetWindowSeparatorChar(), bg, pal, width)
	case dockRowEmpty:
		return editorEmptyRow(selected, bg, pal)
	}
	nameColor := pal.FgDim
	if selected {
		nameColor = pal.Fg
	} else if row.Kind == dockRowAvailable {
		nameColor = pal.FgMute
	}
	var tag string
	switch {
	case row.Custom:
		tag = "yours"
	case row.Fixed != "":
		tag = "pinned " + row.Fixed
	}
	return editorItemRow(row.Name, tag, nameColor, pal.FgMute, selected, bg, pal, width)
}

func editorHeaderRow(label, sep string, bg color.Color, pal chromekit.Palette, width int) string {
	head := overlay.Style(bg).Foreground(pal.FgMute).Bold(true).Render("  " + label)
	rule := max(width-lipgloss.Width(head)-1, 0)
	return head + overlay.Style(bg).Foreground(chromekit.Structure(bg)).Render(" "+strings.Repeat(sep, rule))
}

func editorEmptyRow(selected bool, bg color.Color, pal chromekit.Palette) string {
	return overlay.Style(bg).Foreground(pal.Accent).Bold(true).Render(listMarker(selected)) +
		overlay.Style(bg).Foreground(pal.FgMute).Italic(true).Render("nothing here")
}

func editorItemRow(name, tail string, nameColor, tailInk color.Color, selected bool, bg color.Color, pal chromekit.Palette, width int) string {
	tailW := 0
	if tail != "" {
		tailW = lipgloss.Width(tail) + kitColumnGap
	}
	left := overlay.Style(bg).Foreground(pal.Accent).Bold(true).Render(listMarker(selected)) +
		overlay.Style(bg).Foreground(nameColor).Bold(selected).Render(overlay.Truncate(name, max(width-2-tailW, 1)))
	if tail == "" {
		return left
	}
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(tail), kitColumnGap)
	return left + overlay.Style(bg).Render(strings.Repeat(" ", gap)) + overlay.Style(bg).Foreground(tailInk).Render(tail)
}

func listMarker(selected bool) string {
	if selected {
		return "› "
	}
	return "  "
}

func (m *OS) dockEditorDetail(rows []dockEditorRow) string {
	if m.dockList.Cursor < 0 || m.dockList.Cursor >= len(rows) {
		return ""
	}
	row := rows[m.dockList.Cursor]
	switch {
	case row.Kind == dockRowEmpty && row.Side == dockAvailableSide:
		return "Every part is on the bar"
	case row.Kind == dockRowEmpty:
		return "This side draws nothing"
	case row.Kind == dockRowAvailable:
		return "Not on the bar. Press enter to add it."
	case row.Custom:
		return "Your own cell. Press enter to remove it."
	case row.Fixed != "":
		return "This always draws on the " + row.Fixed + "."
	}
	return "Press shift and an arrow to move it. Past the end it changes side."
}
