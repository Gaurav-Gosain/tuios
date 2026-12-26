package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestAPrevBinaryThatDoesNotStartIsCopiedToMemory: the daemon keeps the file
// it runs open as the fallback of an upgrade. Where that file no longer starts,
// as in a container whose file system refuses a removed file, a copy in memory
// takes its place. A file without the execute permission fails the same way
// everywhere. A file that starts is used as it is.
func TestAPrevBinaryThatDoesNotStartIsCopiedToMemory(t *testing.T) {
	program, err := exec.LookPath("true")
	if err != nil {
		t.Skip("no true command to copy")
	}
	data, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	keep := func(mode os.FileMode) *prevBinary {
		path := filepath.Join(t.TempDir(), "true")
		if err := os.WriteFile(path, data, mode); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return &prevBinary{open: f}
	}

	starts := keep(0o700)
	if got, err := starts.startable(); err != nil || got != starts {
		t.Errorf("a binary that starts became %+v, %v, want the same one", got, err)
	}

	stuck := keep(0o600)
	if err := stuck.tryStart(); err == nil {
		t.Fatal("the file without the execute permission started, so it forces nothing")
	}
	got, err := stuck.startable()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = got.open.Close() }()
	link, err := os.Readlink(got.path)
	if err != nil {
		t.Fatal(err)
	}
	if got == stuck || !strings.HasPrefix(link, memoryFilePrefix) {
		t.Errorf("the fallback is %q, want a copy in memory", link)
	}
	if _, err := got.open.WriteAt([]byte("x"), 0); err == nil {
		t.Error("the copy in memory can still be written")
	}
}
