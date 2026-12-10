package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUndoKeepsAFileThatAppearsBeforeTheMove(t *testing.T) {
	for _, kind := range []string{"rename", "move", "trash"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			was, now := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
			if err := os.WriteFile(now, []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}
			u := filesUndo{kind: kind, pairs: [][2]string{{was, now}}, at: []fileStamp{stampOf(now)}}
			beforeUndoMove = func(dst string) {
				if err := os.WriteFile(dst, []byte("theirs"), 0o644); err != nil {
					t.Errorf("race write: %v", err)
				}
			}
			t.Cleanup(func() { beforeUndoMove = nil })
			msg := undoFilesChange(u)
			for path, want := range map[string]string{was: "theirs", now: "mine"} {
				got, err := os.ReadFile(path)
				if err != nil || string(got) != want {
					t.Fatalf("%s = %q, %v; want %q", filepath.Base(path), got, err, want)
				}
			}
			if !strings.Contains(msg.warn, "A new a.txt is there now") {
				t.Fatalf("warn = %q, want the new a.txt named", msg.warn)
			}
		})
	}
}
