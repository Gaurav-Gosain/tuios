package fileops

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func raceOnce(t *testing.T, content string) {
	t.Helper()
	fired := false
	beforePublish = func(dst string) {
		if fired {
			return
		}
		fired = true
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			t.Errorf("race write: %v", err)
		}
	}
	t.Cleanup(func() { beforePublish = nil })
}

func TestRenameKeepsAFileThatAppearsBeforeTheRename(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "a.txt"), "mine")
	raceOnce(t, "theirs")
	if _, err := Rename(dir, "a.txt", "b.txt"); err == nil || Explain(err) != "That name is already in use." {
		t.Fatalf("Rename over a new file: err %v, want the name in use", err)
	}
	if got := readFile(t, filepath.Join(dir, "a.txt")); got != "mine" {
		t.Fatalf("a.txt = %q, want mine", got)
	}
	if got := readFile(t, filepath.Join(dir, "b.txt")); got != "theirs" {
		t.Fatalf("b.txt = %q, want theirs", got)
	}
}

func TestPasteKeepsAFileThatAppearsBeforeTheRename(t *testing.T) {
	for _, move := range []bool{false, true} {
		t.Run(map[bool]string{false: "copy", true: "move"}[move], func(t *testing.T) {
			from, to := t.TempDir(), t.TempDir()
			src := filepath.Join(from, "a.txt")
			mustWrite(t, src, "mine")
			raceOnce(t, "theirs")
			renamed := 0
			dst, err := PasteOne(to, src, move, &renamed)
			if err != nil {
				t.Fatalf("PasteOne: %v", err)
			}
			if got := readFile(t, filepath.Join(to, "a.txt")); got != "theirs" {
				t.Fatalf("a.txt = %q, want theirs", got)
			}
			if dst != filepath.Join(to, "a (1).txt") || renamed != 1 {
				t.Fatalf("landed at %s, renamed %d; want a (1).txt, 1", dst, renamed)
			}
			if got := readFile(t, dst); got != "mine" {
				t.Fatalf("%s = %q, want mine", dst, got)
			}
		})
	}
}

func failCopyAfter(t *testing.T, n int64) {
	t.Helper()
	saved := copyContents
	copyContents = func(dst, src *os.File) error {
		if _, err := io.CopyN(dst, src, n); err != nil {
			return err
		}
		return errors.New("disk went away")
	}
	t.Cleanup(func() { copyContents = saved })
}

func writeAll(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, path, content)
}

func TestAFailedCopyLeavesNoPartialFile(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	writeAll(t, filepath.Join(from, "tree", "one.txt"), "first file")
	writeAll(t, filepath.Join(from, "tree", "two.txt"), "second file")
	mustWrite(t, filepath.Join(from, "big.bin"), "0123456789abcdef")
	failCopyAfter(t, 4)

	for _, name := range []string{"big.bin", "tree"} {
		if err := CopyTree(filepath.Join(from, name), filepath.Join(to, name)); err == nil {
			t.Fatalf("CopyTree %s: no error", name)
		}
	}
	if names := namesIn(t, to); len(names) != 0 {
		t.Fatalf("a failed copy left %v", names)
	}
}

func TestAFailedCrossDiskMoveKeepsTheSource(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	writeAll(t, filepath.Join(from, "tree", "one.txt"), "first file")
	failCopyAfter(t, 2)
	crossDevice := true
	if err := pasteTo(filepath.Join(from, "tree"), filepath.Join(to, "tree"), true, &crossDevice); err == nil {
		t.Fatal("pasteTo: no error")
	}
	if got := readFile(t, filepath.Join(from, "tree", "one.txt")); got != "first file" {
		t.Fatalf("source = %q", got)
	}
	if names := namesIn(t, to); len(names) != 0 {
		t.Fatalf("a failed move left %v", names)
	}
}

func TestACopyKeepsTheModeAndTheTime(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	src := filepath.Join(from, "run.sh")
	mustWrite(t, src, "#!/bin/sh\n")
	if err := os.Chmod(src, 0o750); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(src)
	old := info.ModTime().Add(-48 * time.Hour)
	if err := os.Chtimes(src, old, old); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(to, "run.sh")
	if err := CopyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	got, _ := os.Stat(dst)
	if got.Mode().Perm() != 0o750 || !got.ModTime().Equal(old) {
		t.Fatalf("copy mode %v time %v, want 0750 and %v", got.Mode().Perm(), got.ModTime(), old)
	}
	if names := namesIn(t, to); len(names) != 1 {
		t.Fatalf("folder holds %v, want only run.sh", names)
	}
}
