package tutor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/learn/lessons"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func TestTutorFinishReportsTheLastSave(t *testing.T) {
	if err := theme.Initialize(""); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "progress")
	store := loadProgress(filepath.Join(dir, "tutor.json"))
	if err := os.WriteFile(dir, []byte("busy"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := &Model{store: store, track: &lessons.Track{ID: "basics", Title: "The basics"}, file: &lessons.File{}, w: 100, h: 30, scr: scrFinish}
	m.onFinish(map[string]any{"seconds": 10})
	if !strings.Contains(m.View().Content, "did not save your progress") {
		t.Fatal("The finish screen hides the failed save.")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	m.onFinish(map[string]any{"seconds": 12})
	if m.saveErr != "" || strings.Contains(m.View().Content, "did not save your progress") {
		t.Fatal("The finish screen still shows the previous error.")
	}
}
