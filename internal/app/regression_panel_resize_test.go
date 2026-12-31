package app

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func TestPanelResizeWithEqualTextLengths(t *testing.T) {
	var k kitLayers
	for _, size := range [][2]int{{79, 24}, {63, 30}, {79, 24}} {
		w, h := size[0], size[1]
		k.begin("settings", w, h, theme.UIPtr(), false)
		layer := lipgloss.NewLayer(k.end("settings"))
		if layer.Width() != w || layer.Height() != h {
			t.Fatalf("The layer is %d by %d. It must be %d by %d.", layer.Width(), layer.Height(), w, h)
		}
	}
}
