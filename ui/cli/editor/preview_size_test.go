package editor

import "testing"

func TestPreviewSizeMenuTakesKeys(t *testing.T) {
	e, h := shopAt(t, 120, 36)
	h.Press("f5")
	click(t, h, "This window")
	has(t, h, "Enter to choose")
	h.Press("down", "down", "down", "enter")
	if e.menu != nil || e.mode != trying || e.canvas.W != 44 {
		t.Fatalf("Phone did not change the preview:\n%s", h.Text())
	}
	click(t, h, "Phone")
	h.Press("up", "esc")
	if e.menu != nil || e.mode != trying || e.canvas.W != 44 {
		t.Fatalf("Escape did not keep the size:\n%s", h.Text())
	}
	h.Press("f5")
	if e.mode != building {
		t.Fatal("F5 did not return to Build")
	}
}
