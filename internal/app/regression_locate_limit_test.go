package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/locate"
)

func TestLocateDoesNotSubstituteTheLastLoadedLine(t *testing.T) {
	m, _ := sectionsTestOS(t, 120, 40)
	path := filepath.Join(t.TempDir(), "long.txt")
	if err := os.WriteFile(path, []byte("first\n"+strings.Repeat("x", locatePreviewMax)+"\nlast"), 0600); err != nil {
		t.Fatal(err)
	}
	m.locate.preview = loadLocatePreview(path)
	m.addLocateHits([]locate.Hit{{Path: path, Line: 3}, {Path: path, Line: 1}})
	preview := func() string { return strings.Join(m.locatePreviewLines(100), "\n") }
	if !strings.Contains(preview(), "preview limit") {
		t.Fatal("The preview did not report its limit.")
	}
	m.locate.list.Cursor = 1
	if strings.Contains(preview(), "preview limit") {
		t.Fatal("The first line should still have a preview.")
	}
}
