package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFilesEditorLeavesPreviewAndList(t *testing.T) {
	m := &OS{Settings: config.Global}
	m.Settings.SidebarEditor = "vi"
	m.explorer.open, m.explorer.look = true, true
	m.quickLook = quickLookState{open: true, files: true, inside: true, target: quickLookTarget{host: "other", path: "/work/a.txt"}}
	if cmd := m.QuickLookOpenEditor(); cmd == nil {
		t.Fatal("No editor request.")
	}
	if m.explorer.open || m.explorer.look || m.quickLook.open {
		t.Fatal("Files still covers the editor.")
	}
}
