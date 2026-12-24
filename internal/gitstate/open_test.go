//go:build unix

package gitstate

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestOpenTakesARegularFileOnly: a pipe, a device or a folder in the place of a
// file of a repository is an error at once, also behind a link.
func TestOpenTakesARegularFileOnly(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	if err := os.WriteFile(at("file"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(at("pipe"), 0o600); err != nil {
		t.Skip(err)
	}
	for link, target := range map[string]string{"to-file": "file", "to-pipe": "pipe", "to-device": "/dev/zero"} {
		if err := os.Symlink(target, at(link)); err != nil {
			t.Fatal(err)
		}
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for name, ok := range map[string]bool{"file": true, "to-file": true, "pipe": false, "to-pipe": false, "to-device": false, ".": false, "missing": false} {
			if data, err := ReadSmall(at(name)); (err == nil) != ok || ok && len(data) == 0 {
				t.Errorf("%s: %q, %v", name, data, err)
			}
		}
	}()
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("a read waits")
	}
}
