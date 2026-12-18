package app

import (
	"io"
	"os"
	"strings"
	"testing"
)

// TestAPaneEmulatorThatShrinksLeavesNoCellsOfItsOldWidth.
//
// A kept frame is the previous frame with only the pane's cells copied again,
// and the copy covers the smaller of the pane's box and its emulator. When
// the emulator got narrower and the box did not, as while the daemon's echo of
// a resize is on its way, the cells past the new width stayed from the frame
// before, where a fresh frame draws the box's empty body. The e2e suite's
// frame check caught it under load as a cell of the old workspace in
// TestWorkspaceSwitchSlides.
//
// Negative control: dropping the emulator size from keptCanvas.matches keeps
// the frame, and both the frame check and the cell check fail.
func TestAPaneEmulatorThatShrinksLeavesNoCellsOfItsOldWidth(t *testing.T) {
	report := t.TempDir() + "/frame-check.log"
	prev := frameCheckPath
	frameCheckPath = report
	t.Cleanup(func() { frameCheckPath = prev })

	m := keyPaneOS(t, io.Discard)
	w := m.Windows[0]
	cols, rows := w.Terminal.Width(), w.Terminal.Height()
	w.LockIO()
	for y := range rows {
		_, _ = w.Terminal.Write([]byte("\x1b[" + itoa(y+1) + ";1H" + strings.Repeat("A", cols)))
	}
	w.UnlockIO()
	w.MarkContentDirty()
	m.MarkAllDirty()
	keyFrame(m)
	typeKey(m, 0)
	keyFrame(m)
	if !m.canvasKept {
		t.Fatal("a typed key did not keep the canvas, so the kept frame is not under test")
	}

	narrow := cols / 2
	w.LockIO()
	w.Terminal.Resize(narrow, rows)
	w.UnlockIO()
	w.MarkContentDirty()
	m.renderSkipped = false
	keyFrame(m)

	if b, err := os.ReadFile(report); err == nil && len(b) > 0 {
		t.Fatalf("ASSERTION: the frame after the emulator shrank is not a fresh compose: %s", b)
	}
	if m.canvasKept {
		t.Fatal("ASSERTION: the frame after the emulator shrank was kept")
	}
	pane := paneContentRect(w)
	for y := pane.Min.Y; y < pane.Min.Y+rows && y < pane.Max.Y; y++ {
		for x := pane.Min.X + narrow; x < pane.Max.X; x++ {
			if c := m.renderCanvas.CellAt(x, y).Content; c == "A" {
				t.Fatalf("ASSERTION: cell %d,%d past the emulator's new width still shows %q from the wider frame (kept %v)", x, y, c, m.canvasKept)
			}
		}
	}
}
