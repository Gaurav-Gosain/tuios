package input

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

type selectionRead struct {
	rows  *terminal.HistoryRead
	shape selectionShape
	tail  string
}

func (r *selectionRead) Len() int { return r.rows.Len() }

func (r *selectionRead) Text(ctx context.Context) (string, error) {
	var text strings.Builder
	err := r.rows.Rows(ctx, func(y int, line uv.Line, wrapped, padded bool) {
		r.shape.writeRow(&text, y, line, wrapped, padded)
	})
	if err != nil {
		return "", err
	}
	text.WriteString(r.tail)
	return vt.StripSixelMarkers(strings.TrimRight(text.String(), "\n")), nil
}

func takeSelection(cm *terminal.CopyMode, grid terminal.CopyGrid) (string, *selectionRead) {
	if w, ok := grid.(*terminal.Window); ok {
		s := shapeOfSelection(cm)
		if rows := w.ReadHistory(s.start.Y, s.end.Y+1); rows != nil {
			var tail strings.Builder
			s.writeRows(&tail, grid, rows.End())
			return "", &selectionRead{rows: rows, shape: s, tail: tail.String()}
		}
	}
	return vt.StripSixelMarkers(extractVisualText(cm, grid)), nil
}

func windowSelection(window *terminal.Window) (string, *selectionRead) {
	if !window.HasSelection() {
		return "", nil
	}
	window.RLockIO()
	defer window.RUnlockIO()
	window.HoldScrollAnchorAt(window.ScrollbackLen())
	if window.Terminal == nil || !window.HasSelection() {
		return "", nil
	}
	return takeSelection(window.CopyMode, window)
}

func readSelection(o *app.OS, window *terminal.Window, read *selectionRead, then func(text string) tea.Cmd) tea.Cmd {
	return o.ReadCopy(app.CopyRead{
		Sources: []app.CopySource{read},
		Then:    func(texts []string) tea.Cmd { return then(texts[0]) },
		Keys:    window.CopyModeVisible(),
	})
}

func copyWindowSelection(o *app.OS, window *terminal.Window) tea.Cmd {
	text, read := windowSelection(window)
	if read != nil {
		o.NoteCopyFlash(window)
		return readSelection(o, window, read, o.CopyFromEditor)
	}
	return tea.Batch(o.CopyToClipboard(text), o.SaveToPasteBuffers(text))
}
