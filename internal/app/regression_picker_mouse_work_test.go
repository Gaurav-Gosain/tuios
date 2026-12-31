package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/locate"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

func TestMouseMovementLoadsTheLocationPreview(t *testing.T) {
	m, _ := sectionsTestOS(t, 120, 40)
	dir := t.TempDir()
	m.locate = locateState{open: true, cwd: dir}
	for _, name := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		m.addLocateHits([]locate.Hit{{Path: name, Line: 1}})
	}
	m.addOverlayPanel(overlayPanelHit{Kind: overlayKindLocate, Geo: overlay.Geometry{Width: 30, Height: 10}})
	check := func(want string) {
		t.Helper()
		cmd := m.TakePickerWork()
		if cmd == nil || m.TakePickerWork() != nil {
			t.Fatal("Expected one preview request.")
		}
		m.locatePreviewLoaded(cmd().(locatePreviewMsg))
		if got := m.locate.preview.lines; len(got) != 1 || got[0] != want {
			t.Fatalf("Expected %s. Got %v.", want, got)
		}
	}
	m.overlayRowHover(overlayKindLocate, 1)
	check("two")
	if !m.OverlayMouseWheel(2, 2, true) {
		t.Fatal("The picker did not take the wheel event.")
	}
	check("one")
}
