package app

import (
	"image/color"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func TestCopyCursorContrast(t *testing.T) {
	prev := theme.CurrentThemeID()
	t.Cleanup(func() { _ = theme.Initialize(prev) })
	if err := theme.Initialize(theme.NoneID); err != nil {
		t.Fatal(err)
	}
	m := newNarrowOS(t, 80, 24)
	m.Settings.CopyCursorBg = config.DefaultCopyCursorBg
	m.Settings.CopyCursorFg = ""
	for _, ink := range []color.RGBA{{238, 238, 238, 255}, {32, 32, 32, 255}} {
		m.setHostFg(ink)
		cursor := m.marks().cursor
		fg := cursor.GetForeground()
		if chromekit.IsNoColor(fg) {
			fg = ink
		}
		if got := theme.ContrastRatio(fg, cursor.GetBackground()); got < theme.ContrastFloor {
			t.Errorf("copy cursor contrast with host ink %v is %.2f", ink, got)
		}
	}
	m.Settings.CopyCursorFg = "#ffffff"
	if r, g, b, _ := m.marks().cursor.GetForeground().RGBA(); r != 65535 || g != 65535 || b != 65535 {
		t.Error("the copy cursor ignored the configured foreground")
	}
}
