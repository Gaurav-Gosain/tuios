package openedcopy

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestKeepLinksInside keeps the links of an opened folder that stay in it.
func TestKeepLinksInside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("making a link needs a right that most accounts lack")
	}
	top := t.TempDir()
	dir := filepath.Join(top, "copy")
	if err := os.MkdirAll(filepath.Join(dir, "sub", "deep"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(top, "own.txt"), filepath.Join(dir, "a.txt")} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keep := map[string]string{"in": "a.txt", "sub/up": "../a.txt", "later": "not-yet.txt", "sub/deep/home": "../.."}
	drop := map[string]string{"abs": filepath.Join(top, "own.txt"), "out": "../own.txt", "chain": "out", "round": "sub/deep/home/../own.txt", "gone": "/no/such/file"}
	for _, set := range []map[string]string{keep, drop} {
		for name, target := range set {
			if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := KeepLinksInside(dir); err != nil {
		t.Fatal(err)
	}
	for name := range keep {
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s stays in the folder and is gone: %v", name, err)
		}
	}
	for name := range drop {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s leads out of the folder and is still there", name)
		}
	}
	if _, err := os.Stat(filepath.Join(top, "own.txt")); err != nil {
		t.Errorf("the file outside is gone: %v", err)
	}
	if err := KeepLinksInside(filepath.Join(dir, "in")); err == nil {
		t.Error("a copy that is a link must not open")
	}
}
