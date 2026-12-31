package input

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

func TestSidebarPressKeepsCapturePastPaneEdge(t *testing.T) {
	o, w := floatingPane(t)
	w.Rail = "reporter"
	var got strings.Builder
	w.DaemonWriteFunc = func(b []byte) error {
		_, err := got.Write(b)
		return err
	}
	w.WriteOutput([]byte("\x1b[?1003h\x1b[?1006h\x1b]7731;tuios-pointer-capture;on\a"))
	if !w.PointerCapture() || !w.Terminal.HasMouseMode() {
		t.Fatal("The pane did not enable mouse capture.")
	}
	sendMouseToWindow(o, w, uv.MouseClickEvent{X: 2, Y: 2, Button: uv.MouseLeft})
	if o.PointerCaptureOwner != w.ID {
		t.Fatal("The press did not start capture.")
	}
	got.Reset()
	mouse := tea.Mouse{X: w.X + w.Width + 5, Y: w.Y + 3, Button: tea.MouseLeft}
	if !pointerCaptureMotion(o, mouse) || !strings.HasSuffix(got.String(), "M") {
		t.Fatalf("The pane lost the drag outside its edge. It received %q.", got.String())
	}
	got.Reset()
	if !pointerCaptureRelease(o, mouse) || !strings.HasSuffix(got.String(), "m") || o.PointerCaptureOwner != "" {
		t.Fatalf("The pane did not finish the drag. It received %q.", got.String())
	}
}
