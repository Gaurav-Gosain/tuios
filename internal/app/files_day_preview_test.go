package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesDayPreviewName(t *testing.T) {
	cfg := config.DefaultConfig()
	m := &OS{Settings: config.Global, UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg)}
	for _, tail := range []string{"東.png", "西.png"} {
		name := strings.Repeat("Harbour recording ", 5) + tail
		m.quickLook.target = quickLookTarget{path: "/mixes/" + name, name: name}
		for _, scale := range []float64{0, 1.25} {
			m.quickLook.zoom.Scale = scale
			title := ansi.Strip(m.filesLookHeader(m.overlayUI(), 56))
			if ansi.StringWidth(title) != 56 || !strings.Contains(title, "Har") || !strings.Contains(title, tail) || scale > 0 && !strings.Contains(title, "125%") {
				t.Errorf("Want %q at scale %g in %q", tail, scale, title)
			}
		}
	}
}
