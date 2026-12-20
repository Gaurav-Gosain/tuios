package theme

import (
	"image/color"
	"testing"

	"github.com/charmbracelet/colorprofile"
)

// TestStatusInksClearMarkFloorOnEveryTheme: every status ink of the chrome
// palette (accent, warn, success, info, warning, attention, busy) measures at
// least 3:1 on the chrome surface, on every shipped theme, the floor WCAG sets
// for a mark. Negative control: drop liftInks from chromekit.Derive.
func TestStatusInksClearMarkFloorOnEveryTheme(t *testing.T) {
	prev := ColorProfile()
	SetColorProfile(colorprofile.TrueColor)
	t.Cleanup(func() {
		SetColorProfile(prev)
		_ = Initialize("")
	})
	EnsureRegistry()
	failed := 0
	for _, id := range AvailableThemes() {
		if err := Initialize(id); err != nil || Current() == nil {
			continue
		}
		p := UI()
		for name, ink := range map[string]color.Color{
			"accent": p.Accent, "warn": p.Warn, "success": p.Success, "info": p.Info,
			"warning": p.Warning, "attention": p.Attention, "busy": p.Busy,
		} {
			if ink == nil {
				continue
			}
			if r := ContrastRatio(ink, p.Surface); r < MarkFloor-0.005 {
				failed++
				if failed <= 10 {
					t.Errorf("%s: %s measures %.2f:1 on the surface, want %.1f:1", id, name, r, MarkFloor)
				}
			}
		}
	}
	if failed > 10 {
		t.Errorf("%d inks in all are under the floor", failed)
	}
}
