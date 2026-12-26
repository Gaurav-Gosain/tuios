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

func TestUndoNewFolder(t *testing.T) {
	for _, kind := range []string{"empty", "nonempty", "file", "folder", "link", "late file"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			m := &OS{}
			m.filesCur().Dir = dir
			m.FilesNew()
			m.FilesPromptType("new/")
			created := m.FilesPromptSubmit()().(filesOpMsg)
			if created.undo == nil {
				t.Fatalf("No undo for the folder: %+v", created)
			}
			m.HandleFilesOp(created)
			name := filepath.Join(dir, "new")
			moved := filepath.Join(dir, "moved")
			replace := func(dst string) {
				if err := os.Rename(dst, moved); err != nil {
					t.Fatal(err)
				}
				var err error
				switch kind {
				case "folder":
					err = os.Mkdir(dst, 0o700)
				case "link":
					err = os.Symlink(moved, dst)
					if err != nil {
						t.Skip(err)
					}
				default:
					err = os.WriteFile(dst, []byte("keep"), 0o600)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			switch kind {
			case "empty":
				if msg := m.FilesUndo()().(filesOpMsg); msg.warn != "" {
					t.Fatal(msg.warn)
				}
				if _, err := os.Lstat(name); !os.IsNotExist(err) {
					t.Fatalf("Expected an absent folder, got %v", err)
				}
				return
			case "nonempty":
				if err := os.WriteFile(filepath.Join(name, "note"), []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "late file":
				beforeUndoMove = replace
				t.Cleanup(func() { beforeUndoMove = nil })
			default:
				replace(name)
			}
			msg := m.FilesUndo()().(filesOpMsg)
			if _, err := os.Lstat(name); err != nil || msg.warn == "" || msg.note != "" {
				t.Fatalf("Expected undo to leave %s and warn, got %v, %q", kind, err, msg.warn)
			}
			switch kind {
			case "link":
				if target, err := os.Readlink(name); err != nil || target != moved {
					t.Fatalf("Link target = %q, %v", target, err)
				}
			case "folder":
				if fi, err := os.Stat(moved); err != nil || !fi.IsDir() {
					t.Fatalf("Expected the original folder at %s, got %v", moved, err)
				}
			default:
				if kind == "nonempty" {
					name = filepath.Join(name, "note")
				}
				if got, err := os.ReadFile(name); err != nil || string(got) != "keep" {
					t.Fatalf("Contents = %q, %v", got, err)
				}
			}
		})
	}
}
