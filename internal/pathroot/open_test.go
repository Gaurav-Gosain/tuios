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

// TestAFolderSwappedAtEachMomentIsNotFollowed swaps the folder a for a link at
// one exact moment of each change. The change is refused, or it lands in the
// folder that was opened, which has the name a.kept by then.
func TestAFolderSwappedAtEachMomentIsNotFollowed(t *testing.T) {
	p := filepath.FromSlash
	for name, op := range map[string]struct {
		do   func(root *os.Root) error
		made string
	}{
		"write":       {func(root *os.Root) error { return writeIn(root, p("a/b/f")) }, "a.kept/b/f"},
		"create":      {func(root *os.Root) error { return writeIn(root, p("a/b/new")) }, "a.kept/b/new"},
		"rename from": {func(root *os.Root) error { return Rename(root, p("a/b/f"), p("other/f")) }, "other/f"},
		"rename to":   {func(root *os.Root) error { return Rename(root, p("other/g"), p("a/b/g")) }, "a.kept/b/g"},
		"rename in":   {func(root *os.Root) error { return Rename(root, p("a/b/f"), p("a/b/h")) }, "a.kept/b/h"},
		"make":        {func(root *os.Root) error { return MkdirAll(root, p("a/b/c"), 0o700) }, "a.kept/b/c"},
	} {
		for _, at := range [][2]string{{"checked", "a"}, {"opened", "a"}, {"checked", "b"}, {"opened", "b"}} {
			t.Run(name+", "+at[0]+" "+at[1], func(t *testing.T) {
				root, dir := openFolders(t)
				a, link := filepath.Join(dir, "a"), filepath.Join(dir, "a.link")
				mustLink(t, "secret", link)
				swapped, held := false, false
				testMoment = func(moment, name string) {
					if swapped || held || moment != at[0] || name != at[1] {
						return
					}
					err := os.Rename(a, filepath.Join(dir, "a.kept"))
					if err != nil && runtime.GOOS == "windows" && at == [2]string{"opened", "b"} {
						held = true
						return
					}
					if err := errors.Join(err, os.Rename(link, a)); err != nil {
						t.Fatalf("setup: the swap: %v", err)
					}
					swapped = true
				}
				t.Cleanup(func() { testMoment = nil })
				err := op.do(root)
				if !swapped && !held {
					t.Fatal("setup: the moment did not come")
				}
				if held {
					t.Log("the system does not rename a while a folder in it is open")
				} else if at == [2]string{"checked", "a"} {
					if !errors.Is(err, ErrLink) {
						t.Errorf("the change answered %v, want ErrLink", err)
					}
				} else if err != nil && runtime.GOOS == "windows" {
					t.Logf("the system refuses the change in the moved folder: %v", err)
				} else if err != nil {
					t.Errorf("the change in the open folder: %v", err)
				} else if _, err := os.Lstat(filepath.Join(dir, p(op.made))); err != nil {
					t.Errorf("the change is not in the open folder: %v", err)
				}
				entries, err := os.ReadDir(filepath.Join(dir, "secret", "b"))
				if err != nil || len(entries) != 1 || entries[0].Name() != "f" {
					t.Errorf("the folder behind the link holds %v, %v, want only its own file", entries, err)
				}
				if b, _ := os.ReadFile(filepath.Join(dir, "secret", "b", "f")); string(b) != "kept" {
					t.Errorf("the file behind the link holds %q", b)
				}
			})
		}
	}
}

// TestARenameBetweenFoldersKeepsTheRulesOfRename: a file is replaced, and a
// folder is not.
func TestARenameBetweenFoldersKeepsTheRulesOfRename(t *testing.T) {
	root, dir := openFolders(t)
	p := filepath.FromSlash
	if err := os.WriteFile(filepath.Join(dir, "other", "g"), []byte("moved"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Rename(root, p("other/g"), p("a/b/f")); err != nil {
		t.Errorf("a rename onto a file: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a", "b", "f")); string(b) != "moved" {
		t.Errorf("the replaced file holds %q", b)
	}
	if err := os.Mkdir(filepath.Join(dir, "other", "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Rename(root, p("a/b/f"), p("other/b")); err == nil {
		t.Error("a file replaced a folder")
	}
	if err := Rename(root, p("a/b"), p("other/moved")); err != nil {
		t.Errorf("a rename of a folder: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "other", "moved", "f")); string(b) != "moved" {
		t.Errorf("the file in the moved folder holds %q", b)
	}
	if err := Rename(root, p("a/none"), p("other/none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a rename of a missing file: %v", err)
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
