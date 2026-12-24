package app

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const quitMenuInnerWidth = 38

func (m *OS) renderQuitMenu() (string, overlay.Geometry, []overlayRowHit) {
	pal := m.dialogUI(dialogKindQuit)
	width := overlay.DialogFitWidth(quitMenuInnerWidth, m.modalRoomWidth())
	title := "Quit TUIOS"
	if m.IsDaemonSession && m.SessionName != "" {
		title = "Session: " + printableTitle(m.SessionName)
	}
	count := len(m.QuitMenuItems)
	visible := min(count, max(m.GetRenderHeight()-answerDialogFrame+1, 1))
	m.quitList.Scroll = scrollWindow(m.quitList.Scroll, m.quitList.Cursor, count, visible)
	var body []string
	if count == 0 {
		body = append(body, dialogTitleLine("Nothing to quit", max(width-1, 1), width, pal.Fg, pal.Canvas))
	}
	for i := m.quitList.Scroll; i < min(m.quitList.Scroll+visible, count); i++ {
		it, on := m.QuitMenuItems[i], i == m.quitList.Cursor
		ink := pal.FgDim
		switch {
		case it.Warn:
			ink = pal.Warn
		case on:
			ink = pal.Fg
		}
		body = append(body, dialogAnswerLine(it.Label, it.Key, ink, on, width, pal))
	}
	content, geo := overlay.Dialog{
		Title: title, Width: width, Body: strings.Join(body, "\n"), Room: m.askPanelRoom(),
		Hints: []overlay.Hint{
			{Key: overlay.EnterKey(), Label: "choose"},
			{Key: "q", Label: "default"},
			{Key: "esc", Label: "cancel"},
		},
	}.Render(pal)
	var hits []overlayRowHit
	if count > 0 {
		for i := range body {
			y, idx := geo.BodyY+i, m.quitList.Scroll+i
			hits = append(hits, overlayRowHit{Rect: overlay.Rect{X0: 0, Y0: y, X1: geo.Width, Y1: y + 1}, Idx: idx, Focus: idx == m.quitList.Cursor})
		}
	}
	return content, geo, hits
}
