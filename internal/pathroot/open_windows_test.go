package pathroot

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestARenameBetweenFoldersRefusesASpecialName: these names mean a device, a
// stream or another folder on Windows.
func TestARenameBetweenFoldersRefusesASpecialName(t *testing.T) {
	root, _ := openFolders(t)
	src, a, err := OpenParent(root, filepath.Join("other", "g"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	for _, name := range []string{"NUL", "f:stream", "..", ".", "", `b\x`, "b/x"} {
		if err := RenameAcross(src, a, root, name); err == nil {
			t.Errorf("a rename to %q worked", name)
		}
	}
	if err := RenameAcross(src, a, root, "dot."); err != nil {
		t.Error(err)
	}
	if _, err := root.Lstat("dot"); err != nil {
		t.Errorf("the name with a dot at the end: %v", err)
	}
}

// TestAJunctionInsideTheRootIsRefused: a junction needs no rights to make, so
// it stands in for a folder on Windows the way a symlink does elsewhere.
func TestAJunctionInsideTheRootIsRefused(t *testing.T) {
	root, dir := openFolders(t)
	a := filepath.Join(dir, "a")
	if err := os.RemoveAll(a); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", a, filepath.Join(dir, "secret")).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, out)
	}
	refuseLinkedFolder(t, root, dir)
}
