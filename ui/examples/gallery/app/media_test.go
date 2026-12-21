package app

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/ui/hit"
	"tuios.dev/ui/uitest"
)

// TestMediaViewerTakesTheWheel turns the wheel over the image viewer on a
// media page that scrolls. The viewer must zoom, and the page must stay put.
//
// NEGATIVE CONTROL: with the page scroll handling the wheel before the
// panels, the page scrolls and the readout still shows the fit.
func TestMediaViewerTakesTheWheel(t *testing.T) {
	ti := ThemeIndex("tokyonight")
	m := New(120, 30)
	m.Show(PageIndex("media"), ti, 0)
	h := uitest.New(m.UI(), 120, 30, Fitted(ti, 0))
	h.Now = ShotTime
	h.Draw()
	r, ok := h.Part(hit.Key("gallery.viewer"))
	if !ok {
		t.Fatalf("the media page shows no image viewer:\n%s", h.Text())
	}
	if !strings.Contains(h.Screen()[r.Rect.Y+r.Rect.H-2], "Fit") {
		t.Fatalf("the viewer does not start at the fit:\n%s", h.Text())
	}
	x, y := r.Rect.X+r.Rect.W/2, r.Rect.Y+r.Rect.H/2
	for range 3 {
		h.Wheel(x, y, -1)
	}
	h.Advance(time.Second)
	after, ok := h.Part(hit.Key("gallery.viewer"))
	if !ok || after.Rect != r.Rect {
		t.Fatalf("ASSERTION: the wheel over the viewer moved the page: %+v, was %+v", after.Rect, r.Rect)
	}
	if row := h.Screen()[r.Rect.Y+r.Rect.H-2]; strings.Contains(row, "Fit") || !strings.Contains(row, "%") {
		t.Fatalf("ASSERTION: the wheel over the viewer did not zoom it: %q", strings.TrimSpace(row))
	}
}
