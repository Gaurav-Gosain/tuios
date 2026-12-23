package app

import (
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/charmbracelet/x/ansi"
)

const renameDialogWidth = 35

const noteDialogWidth = 60

const renameHintClear = 1

func renameHints() []overlay.Hint {
	return []overlay.Hint{
		{Key: overlay.EnterKey(), Label: "save"},
		{Key: "ctrl+u", Label: "clear"},
		{Key: "esc", Label: "cancel"},
	}
}

func (m *OS) renameCaretCol(inner int) int {
	before, at, _ := m.rename.Parts()
	if _, _, ok := m.rename.Selection(); ok {
		s, c := m.rename.String(), min(max(m.rename.Caret(), 0), len(m.rename.String()))
		before, at = s[:c], ""
		if c < len(s) {
			_, n := utf8.DecodeRuneInString(s[c:])
			at = s[c : c+n]
		}
	}
	return 1 + ansi.StringWidth(chromekit.FieldSigil()) + overlay.FieldCaretCol(before, at, max(inner-4, 1))
}

func (m *OS) renderRenameDialog() (string, overlay.Geometry, int, int, bool) {
	if !m.Renaming() {
		return "", overlay.Geometry{}, 0, 0, false
	}
	pal := m.overlayUI()
	renderW := m.GetRenderWidth()
	want := renameDialogWidth
	if m.RenameKind == RenameNote {
		want = noteDialogWidth
	}
	inner := overlay.DialogFitWidth(want, renderW)

	body := fieldRow(&m.rename, inner, pal.Canvas, pal)

	content, geo := overlay.Dialog{
		Title: m.RenameDialogTitle(),
		Room:  m.askPanelRoom(),
		Width: inner,
		Body:  body,
		Hints: renameHints(),
	}.Render(pal)

	x, y := m.centerOrigin(geo.Width, geo.Height)
	return content, geo, x, y, true
}
