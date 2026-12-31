package editor

import (
	"strings"
	"testing"
)

func TestPasteIntoActivePreviewCell(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "shop")}, 150, 44)
	x, y := at(t, h, "Cups by hour")
	tap(h, x+4, y+6)
	h.Paste("Time,Cups,Note\n7 am,5,x\n8 am,9,y\n")
	h.Press("3")
	h.Paste("7")
	h.Press("enter", "enter")
	if e.pasting() || !strings.Contains(string(e.Source()), `{"time":"8 am","cups":37}`) {
		t.Fatalf("The active cell did not receive the paste. Got %s", e.Source())
	}
}
