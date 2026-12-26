package app

import (
	"image/color"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const (
	sectionEditorInnerWidth  = 46
	sectionEditorVisibleRows = 12
)

var sectionEditorHints = []overlay.Hint{
	{Key: hintListMoveLetters, Label: "select"},
	{Key: "⇧↑↓", Label: "move"},
	{Key: "←→", Label: "share"},
	{Key: overlay.EnterGlyph, Label: "on/off"},
	{Key: "r", Label: "reset"},
	{Key: "u", Label: "undo"},
	{Key: "esc", Label: "close"},
}

func (m *OS) sectionEditorOverlay(rows []railEditorRow) *listOverlay {
	title := "Rail sections"
	if m.ConfigReadOnly {
		title = "Rail sections (this session only)"
	}
	pal := m.overlayUI()
	return &listOverlay{
		Kind:         "sectioneditor",
		Title:        title,
		Width:        sectionEditorInnerWidth,
		MaxVisible:   sectionEditorVisibleRows,
		Count:        len(rows),
		Selected:     m.sectionList.Cursor,
		Scroll:       &m.sectionList.Scroll,
		Hints:        sectionEditorHints,
		HidePosition: true,
		RenderRow: func(i int, selected bool, bg color.Color, pal *chromekit.Palette, width int) string {
			return m.sectionEditorLine(rows[i], selected, bg, pal, width)
		},
		DetailFor: func(width int) []string {
			text := ""
			if m.sectionList.Cursor >= 0 && m.sectionList.Cursor < len(rows) {
				text = sectionEditorDetailFor(rows[m.sectionList.Cursor])
			}
			return describeLines(text, "", width, 1, pal)
		},
		DetailStyled: true,
	}
}

func (m *OS) sectionEditorLayout() (width, rows int, hints []overlay.Hint) {
	return m.listOverlayLayout(m.sectionEditorOverlay(m.sectionEditorRows()))
}

func (m *OS) renderSectionEditor() (string, overlay.Geometry, []overlayRowHit) {
	rows := m.sectionEditorRows()
	cfg := m.sectionEditorOverlay(rows)
	_, visible, _ := m.listOverlayLayout(cfg)
	m.sectionList.Fit(len(rows), visible)
	cfg.Selected = m.sectionList.Cursor
	content, geo, hits := m.renderListOverlay(cfg)
	return content, geo, editorRowHits(hits, func(i int) bool { return rows[i].Kind == railRowHeader })
}

func (m *OS) sectionEditorLine(row railEditorRow, selected bool, bg color.Color, pal *chromekit.Palette, width int) string {
	switch row.Kind {
	case railRowHeader:
		return editorHeaderRow(row.Name, m.Settings.GetWindowSeparatorChar(), bg, pal, width)
	case railRowEmpty:
		return editorEmptyRow(selected, bg, pal)
	}
	nameColor := pal.FgDim
	if selected {
		nameColor = pal.Fg
	} else if row.Kind == railRowAvailable {
		nameColor = pal.FgMute
	}
	tail := ""
	if row.Kind == railRowPlaced {
		tail = sectionShareLabel(row.Share)
	}
	if row.Spacer && row.Kind == railRowAvailable {
		tail = "add"
	}
	name := row.Name
	if row.Spacer {
		name = "spacer"
	}
	ink := pal.FgMute
	if selected && row.Kind == railRowPlaced {
		ink = pal.Fg
	}
	return editorItemRow(name, tail, nameColor, ink, selected, bg, pal, width)
}

func sectionEditorDetailFor(row railEditorRow) string {
	switch {
	case row.Kind == railRowEmpty:
		return "The rail draws nothing"
	case row.Kind == railRowAvailable && row.Spacer:
		return "Empty space. Press enter to add one."
	case row.Kind == railRowAvailable:
		return "Not on the rail. Press enter to add it."
	case row.Spacer && row.Share > 0:
		return "Empty space. It asks for " + sectionShareLabel(row.Share) + " of the rail."
	case row.Spacer && row.Last:
		return "Empty space at the end of the rail."
	case row.Spacer:
		return "Empty space. It takes what is left over."
	case row.Share <= 0:
		return "It takes the lines the others leave."
	}
	return "It takes " + sectionShareLabel(row.Share) + " of the rail at most."
}
