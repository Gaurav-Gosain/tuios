package tutor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnreadableTutorProgressSurvivesEverySave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tutor.json")
	for _, data := range []string{`{"version":1,"tracks":`, `{"version":2,"tracks":{"basics":{"done":["a"]}}}`} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		s := loadProgress(path)
		if s.markStep("basics", "b") == nil || s.markFinished("basics", 15) == nil {
			t.Fatal("The tutor accepted a save over unreadable progress.")
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != data {
			t.Fatal("The tutor replaced previous progress.")
		}
	}
	if err := resetProgress(path); err != nil {
		t.Fatal(err)
	}
	if err := loadProgress(path).markStep("basics", "b"); err != nil {
		t.Fatal(err)
	}
	if n := loadProgress(path).doneCount("basics"); n != 1 {
		t.Fatalf("After reset the tutor saved %d steps.", n)
	}
}
