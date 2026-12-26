package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const sessionCloseInnerWidth = 56

func (m *OS) renderSessionClose() (string, overlay.Geometry, []overlayRowHit) {
	pal := m.dialogUI(dialogKindSessionClose)
	bg := pal.Canvas
	width := overlay.DialogFitWidth(sessionCloseInnerWidth, m.modalRoomWidth())
	rows := m.sessionCloseRowCount()
	m.closeList.Fit(rows, rows)

	toll := m.SessionTollFor(m.SessionCloseTarget)
	if m.closeElsewhere != nil {
		toll = m.closeElsewhere.toll
	} else if m.SessionCloseWindow != "" {
		toll = m.windowToll(m.windowIndexByID(m.SessionCloseWindow))
	} else if m.SessionCloseWorkspace != 0 {
		toll = m.workspaceToll(m.SessionCloseWorkspace)
	}
	tollColor := pal.FgDim
	if toll.Working > 0 || toll.Blocked > 0 {
		tollColor = pal.Warn
	}
	tollLine := toll.Line()
	if m.SessionCloseWindow != "" {
		tollLine = m.windowTollLine(m.windowIndexByID(m.SessionCloseWindow), toll)
	} else if m.closeElsewhere != nil && m.closeElsewhere.line != "" {
		tollLine = m.closeElsewhere.line
	}

	text := []string{
		dialogTitleLine(m.sessionCloseQuestion(), max(width-1, 1), width, pal.Fg, bg),
		dialogBodyLine(tollLine, width, tollColor, bg),
	}
	answers := make([]answerRow, 0, rows+1)
	for i := range rows {
		if i == SessionCloseRowDeleteWorktree {
			if line := m.worktreeTollLine(); line != "" {
				ink := pal.FgDim
				if t := m.SessionCloseWorktreeToll; t != nil && t.Own > 0 {
					ink = pal.Warn
				}
				answers = append(answers, answerRow{line: dialogBodyLine(line, width, ink, bg), idx: -1})
			}
		}
		answers = append(answers, answerRow{line: m.sessionCloseRow(i, width, pal), idx: i, on: i == m.closeList.Cursor})
	}
	return m.renderAnswerDialog(overlay.Dialog{
		Title: m.sessionCloseLabel(),
		Width: width,
		Hints: answerHints("cancel"),
	}, text, answers, pal)
}

func (m *OS) sessionCloseRow(idx, width int, pal *chromekit.Palette) string {
	label := "Cancel"
	destructive := false
	switch idx {
	case SessionCloseRowClose:
		label, destructive = m.sessionCloseLabel(), true
	case SessionCloseRowDeleteWorktree:
		label, destructive = "Delete worktree too", true
	}
	return dialogAnswerRow(label, m.closeList.Cursor == idx, destructive, width, pal)
}
