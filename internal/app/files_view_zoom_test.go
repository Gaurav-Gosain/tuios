package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesZoomShowsTheScaleBesideThePicture(t *testing.T) {
	cfg := config.DefaultConfig()
	m := &OS{UserConfig: cfg, Settings: config.Global, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: 140, Height: 24}
	ql := &m.quickLook
	ql.inside = true
	ql.target.name = "pier.png"
	ql.zoom.Scale = 1.25
	header := func(w int) string { return ansi.Strip(m.filesLookHeader(m.overlayUI(), w)) }
	if s := header(70); !strings.Contains(s, "zoom 125%") || !strings.Contains(s, "0 fit") || !strings.Contains(s, "pier.png") {
		t.Errorf("Missing zoom controls in %q", s)
	}
	ql.target.name = strings.Repeat("山", 40) + ".png"
	if s := header(30); !strings.Contains(s, "zoom 125%") || !strings.Contains(s, "山") || ansi.StringWidth(s) > 30 {
		t.Errorf("Long name hides the scale in %q", s)
	}
	ql.zoom.Scale = 0
	if s := header(70); strings.Contains(s, "125%") {
		t.Error("The scale remains after fit")
	}
}
