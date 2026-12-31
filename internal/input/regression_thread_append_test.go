package input

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestThreadAppendUsesTheThreadText(t *testing.T) {
	o, panes := multiCopyOS(t)
	o.EnterCopyModeFocused()
	mcPress(o, "g", "g", "V")
	w := panes[0]
	o.SaveToPasteBuffers("previous")
	oc := overCopy{cm: w.CopyMode, grid: w, end: func() {}, text: func(start, end terminal.Position, line, block bool) string {
		if !line || block {
			t.Fatal("Expected a line selection.")
		}
		return "joined paragraph"
	}}
	_, cmd := runOverCopyKey(multiKey("a"), o, oc)
	if got := clipboardOf(t, cmd); got != "previous\njoined paragraph" {
		t.Fatalf("The buffer contains %q.", got)
	}
}
