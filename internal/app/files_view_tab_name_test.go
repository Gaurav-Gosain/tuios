package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesTabNamesTheVisibleSide(t *testing.T) {
	cfg := config.DefaultConfig()
	m := &OS{UserConfig: cfg, Settings: config.Global, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: 120, Height: 24}
	m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
	tab := m.filesTabCur()
	tab.cur().Dir = "/recordings"
	tab.two, tab.focus, tab.sides[1] = true, 1, m.newFilesSide("")
	tab.cur().Dir = "/exports"
	m.FilesTwoSides()
	name := m.filesTabName(tab, "<>")
	if !strings.Contains(name, "/exports") || strings.Contains(name, "/recordings") || tab.cur().Dir != "/exports" {
		t.Fatalf("The tab says %q over %q", name, tab.cur().host)
	}
}
