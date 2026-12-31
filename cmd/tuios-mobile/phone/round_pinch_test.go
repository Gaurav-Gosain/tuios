package phone_test

import "testing"

func TestPaneZoomGesture(t *testing.T) {
	r := serverPhone(t)
	r.Resize(360, 640)
	r.settle()
	at := r.box("Terminal build").Center()
	r.Pinch(at, 1.5)
	r.settle()
	if scale := r.a.Settings().TerminalScale; scale != 1.5 {
		t.Errorf("Pinch set the text scale to %v", scale)
	}
	r.Pinch(at, 2.0/3)
	r.settle()
	if r.a.Settings().TerminalScale != 1 || r.b.Pane("w1").Got() != "" {
		t.Error("Pinching back changed the terminal.")
	}
}
