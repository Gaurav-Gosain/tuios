package pathroot

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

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
