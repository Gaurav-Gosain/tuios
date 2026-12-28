package files

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWithinALinkedFolder: the folder of the app is reached through a link on an
// iPhone. A file in it is found by both of its paths, so a copy that leaves the
// list takes its file with it.
func TestWithinALinkedFolder(t *testing.T) {
	base := t.TempDir()
	real, link := filepath.Join(base, "real"), filepath.Join(base, "link")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]bool{
		filepath.Join(link, "in", "a.txt"):           true,
		filepath.Join(root, "in", "a.txt"):           true,
		filepath.Join(base, "in", "a.txt"):           false,
		filepath.Join(link, "in") + "/../../a.txt":   false,
		filepath.Join(base, "really", "in", "a.txt"): false,
	} {
		if got := within(link, file); got != want {
			t.Errorf("within(%s): %v", file, got)
		}
	}
	if within("", filepath.Join(root, "a.txt")) {
		t.Error("no folder holds a file")
	}
}
