package pathroot

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func openFolders(t *testing.T) (*os.Root, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"a/b", "secret/b", "other"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(name)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a/b/f", "secret/b/f", "other/g"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte("kept"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root, dir
}

func writeIn(root *os.Root, rel string) error {
	f, err := OpenFile(root, rel, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString("new")
	return errors.Join(err, f.Close())
}

func refuseLinkedFolder(t *testing.T, root *os.Root, dir string) {
	t.Helper()
	p := filepath.FromSlash
	for name, err := range map[string]error{
		"write":       writeIn(root, p("a/b/f")),
		"create":      writeIn(root, p("a/b/new")),
		"rename from": Rename(root, p("a/b/f"), p("other/f")),
		"rename to":   Rename(root, p("other/g"), p("a/b/g")),
		"rename in":   Rename(root, p("a/b/f"), p("a/b/h")),
		"make":        MkdirAll(root, p("a/b/c"), 0o700),
	} {
		if !errors.Is(err, ErrLink) {
			t.Errorf("%s through a linked folder: %v, want ErrLink", name, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "secret", "b"))
	if err != nil || len(entries) != 1 {
		t.Errorf("the folder behind the link holds %v, %v, want only its own file", entries, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "secret", "b", "f")); string(b) != "kept" {
		t.Errorf("the file behind the link holds %q", b)
	}
}

func mustLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
}

// TestALinkedFolderInsideTheRootIsRefused: os.Root follows a link that stays
// inside the root. These functions do not.
func TestALinkedFolderInsideTheRootIsRefused(t *testing.T) {
	root, dir := openFolders(t)
	if err := os.RemoveAll(filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	mustLink(t, "secret", filepath.Join(dir, "a"))
	refuseLinkedFolder(t, root, dir)
}

// TestALinkedFileIsRefused: the last part is a link to a file, or to nothing.
func TestALinkedFileIsRefused(t *testing.T) {
	root, dir := openFolders(t)
	mustLink(t, "g", filepath.Join(dir, "other", "link"))
	mustLink(t, "missing", filepath.Join(dir, "other", "empty"))
	for _, name := range []string{"link", "empty"} {
		if err := writeIn(root, filepath.Join("other", name)); !errors.Is(err, ErrLink) {
			t.Errorf("a write to the link %s: %v, want ErrLink", name, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "other", "g")); string(b) != "kept" {
		t.Errorf("the target holds %q", b)
	}
	if _, err := os.Lstat(filepath.Join(dir, "other", "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the write made the target of the link: %v", err)
	}
}

// TestPlainFoldersWork is the same work with no link on the path.
func TestPlainFoldersWork(t *testing.T) {
	root, dir := openFolders(t)
	p := filepath.FromSlash
	for name, err := range map[string]error{
		"write":  writeIn(root, p("a/b/f")),
		"create": writeIn(root, "top"),
		"make":   MkdirAll(root, p("a/b/c/d"), 0o700),
		"exists": MkdirAll(root, p("a/b"), 0o700),
	} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, mv := range [][2]string{{"a/b/f", "a/b/h"}, {"a/b/h", "other/h"}, {"other/h", "h"}} {
		if err := Rename(root, p(mv[0]), p(mv[1])); err != nil {
			t.Errorf("rename %v: %v", mv, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "h")); string(b) != "new" {
		t.Errorf("the moved file holds %q", b)
	}
	if err := writeIn(root, p("missing/f")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a write into a missing folder: %v", err)
	}
}

// TestAFolderSwappedDuringTheWriteIsNotFollowed swaps the folder for a link
// again and again while files are written. None lands behind the link.
func TestAFolderSwappedDuringTheWriteIsNotFollowed(t *testing.T) {
	root, dir := openFolders(t)
	a, kept := filepath.Join(dir, "a"), filepath.Join(dir, "a.kept")
	link := filepath.Join(dir, "a.link")
	mustLink(t, "secret", link)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Rename(a, kept)
			_ = os.Rename(link, a)
			_ = os.Rename(a, link)
			_ = os.Rename(kept, a)
		}
	}()
	for until := time.Now().Add(300 * time.Millisecond); time.Now().Before(until); {
		_ = writeIn(root, filepath.Join("a", "b", "x"))
		_ = Rename(root, filepath.Join("other", "g"), filepath.Join("a", "b", "g"))
		_ = Rename(root, filepath.Join("a", "b", "g"), filepath.Join("other", "g"))
	}
	close(stop)
	<-done
	entries, err := os.ReadDir(filepath.Join(dir, "secret", "b"))
	if err != nil || len(entries) != 1 {
		t.Errorf("the folder behind the link holds %v, %v, want only its own file", entries, err)
	}
}
