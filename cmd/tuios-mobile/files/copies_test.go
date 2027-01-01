package files

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestBetweenLinkedFolders(t *testing.T) {
	root := t.TempDir()
	s, err := New(Options{Dir: filepath.Join(root, "app")})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, name := range []string{"from", "to"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(name, filepath.Join(root, name+"-link")); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "from", "notes"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	copyInto := func(dir string) Copy {
		t.Helper()
		c, err := s.Between("", filepath.Join(root, "from-link"), "", filepath.Join(root, dir))
		if err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(10 * time.Second); !c.Ended() && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
			c = s.Copies()[0]
		}
		return c
	}
	c := copyInto("to-link")
	if !c.Complete() {
		t.Fatalf("copy ended %s: %s", c.State, c.Error)
	}
	if got, err := os.ReadFile(filepath.Join(root, "to", "from-link", "notes")); err != nil || string(got) != "data" {
		t.Fatalf("notes: %q %v", got, err)
	}
	outside := filepath.Join(root, "outside")
	if err := os.Mkdir(outside, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "to", "from-link"), filepath.Join(root, "to", "saved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "to", "from-link")); err != nil {
		t.Fatal(err)
	}
	if c := copyInto("to-link"); c.State != "failed" {
		t.Fatalf("copied into the child link: %s", c.State)
	}
	if _, err := os.Lstat(filepath.Join(outside, "notes")); !os.IsNotExist(err) {
		t.Fatalf("file outside the selected folder: %v", err)
	}
}
