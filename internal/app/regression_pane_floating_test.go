package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestResizeWindowByIDSkipsFloatingPane(t *testing.T) {
	w := &terminal.Window{ID: "logs", Workspace: 1, IsFloating: true, X: 24, Y: 6, Width: 40, Height: 14}
	m := &OS{Width: 160, Height: 50, AutoTiling: true, CurrentWorkspace: 1, Windows: []*terminal.Window{w}}
	changed, err := m.ResizeWindowByID(w.ID, "right", 0.1)
	if err != nil || changed || w.X != 24 || w.Width != 40 {
		t.Fatalf("The floating pane moved. Change %v, error %v, x %d, width %d.", changed, err, w.X, w.Width)
	}
}
