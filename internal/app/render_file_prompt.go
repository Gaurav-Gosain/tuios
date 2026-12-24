package app

import (
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const fileDialogWidth = 54

func (m *OS) filePromptTitle() string {
	switch m.filePrompt.Kind {
	case filePromptCreate:
		return "New file or folder"
	case filePromptRename:
		return "Rename"
	case filePromptConfirm:
		if m.filePrompt.Trash {
			return "Move to trash"
		}
		return "Delete permanently"
	}
	return ""
}

func (m *OS) renderFileDialog() (string, overlay.Geometry, []overlayRowHit) {
	if m.filePrompt.Kind == filePromptConfirm {
		return m.renderFileConfirm()
	}
	return m.renderFileNamePrompt()
}

func (m *OS) renderFileNamePrompt() (string, overlay.Geometry, []overlayRowHit) {
	pal := m.dialogUI(dialogKindFile)
	bg := pal.Canvas
	width := overlay.DialogFitWidth(fileDialogWidth, m.modalRoomWidth())

	var body []string
	body = append(body, dialogBodyLine(m.filePromptContext(width), width, pal.FgDim, bg))
	if m.filePrompt.Kind == filePromptRename {
		body = append(body, dialogBodyLine(m.filePromptTargetPath(width), width, pal.FgMute, bg))
	}

	body = append(body, chromekit.Fill(fieldRow(&m.filePrompt.Input, width, bg, pal), width, bg))

	note, ink := m.filePromptNote(), pal.FgMute
	if m.filePrompt.Err != "" {
		note, ink = m.filePrompt.Err, pal.Warn
	}
	body = append(body, dialogBodyLine(note, width, ink, bg))

	content, geo := overlay.Dialog{
		Title: m.filePromptTitle(),
		Width: width,
		Body:  strings.Join(body, "\n"),
		Room:  m.askPanelRoom(),
		Hints: []overlay.Hint{
			{Key: overlay.EnterKey(), Label: "save"},
			{Key: "esc", Label: "cancel"},
		},
	}.Render(pal)
	return content, geo, nil
}

func (m *OS) filePromptContext(width int) string {
	if m.filePrompt.Kind == filePromptRename {
		return "Rename " + printableTitle(m.filePrompt.Target)
	}
	return "In " + truncPathLeft(shortenHome(m.filePrompt.Dir), max(width-4, 1))
}

func (m *OS) filePromptTargetPath(width int) string {
	full := filepath.Join(m.filePrompt.Dir, m.filePrompt.Target)
	return truncPathLeft(shortenHome(full), max(width-4, 1))
}

func (m *OS) filePromptNote() string {
	if m.filePrompt.Kind == filePromptCreate {
		return "Put / at the end to make a folder."
	}
	return "The new name goes in this folder."
}

func (m *OS) renderFileConfirm() (string, overlay.Geometry, []overlayRowHit) {
	pal := m.dialogUI(dialogKindFile)
	bg := pal.Canvas
	width := overlay.DialogFitWidth(fileDialogWidth, m.modalRoomWidth())
	m.filePrompt.List.Cursor = clampInt(m.filePrompt.List.Cursor, 0, fileConfirmRowCount-1)

	path := ""
	if len(m.filePrompt.Paths) > 0 {
		path = truncPathLeft(shortenHome(filepath.Dir(m.filePrompt.Paths[0])), max(width-4, 1))
		if len(m.filePrompt.Paths) == 1 {
			path = truncPathLeft(shortenHome(m.filePrompt.Paths[0]), max(width-4, 1))
		}
	}

	outcomeInk := pal.Warn
	if m.filePrompt.Trash {
		outcomeInk = pal.FgDim
	}

	text := []string{
		dialogTitleLine(m.fileConfirmQuestion(), max(width-1, 1), width, pal.Fg, bg),
		dialogBodyLine(path, width, pal.FgMute, bg),
	}
	text = dialogWrapped(text, m.fileConfirmOutcome(), width, outcomeInk, bg)
	return m.renderAnswerDialog(overlay.Dialog{Title: m.filePromptTitle(), Width: width, Hints: answerHints("cancel")},
		text, answerRows([]string{"Cancel", m.filePromptTitle()}, m.filePrompt.List.Cursor, fileConfirmRowGo, width, pal), pal)
}
