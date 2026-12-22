//go:build unix

package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSweepKeepsAFolderOfAnotherPidNamespace checks a sweep against the folder
// of a process that runs in another pid namespace. That process holds the lock
// of its folder, and its id reads as a dead process, or as this one.
func TestSweepKeepsAFolderOfAnotherPidNamespace(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		pid  int
	}{{"dead", gone.ProcessState.Pid()}, {"same", os.Getpid()}} {
		t.Run(c.name, func(t *testing.T) {
			tmp, _, err := newTemp(context.Background(), "index")
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, strings.TrimSuffix(tempPattern("index", c.pid), "*")+"other")
			if err := os.Rename(tmp.path, dir); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "index"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if n := SweepTemp(); n != 0 {
				t.Fatalf("the sweep removed %d folders that a process still uses", n)
			}
			if _, err := os.Stat(filepath.Join(dir, "index")); err != nil {
				t.Fatalf("the folder in use lost its index: %v", err)
			}
			tmp.remove()
			if n := SweepTemp(); n != 1 {
				t.Fatalf("the sweep removed %d folders after their process ended, want 1", n)
			}
		})
	}
}
