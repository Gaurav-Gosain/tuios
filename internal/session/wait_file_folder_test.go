package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAFileWaitStaysInThePaneFolder(t *testing.T) {
	d, _ := startTestDaemon(t)
	dir := realPath(t.TempDir())
	inside, outside := filepath.Join(dir, "project"), filepath.Join(dir, "private")
	for _, p := range []string{inside, outside} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "f"), []byte("marker of "+filepath.Base(p)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "f"), filepath.Join(inside, "link")); err != nil {
		t.Skip(err)
	}
	sess, err := d.manager.CreateSession("work", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	sess.SetStartDir(inside)
	w, err := sess.AddDaemonWindow("w", nil)
	if err != nil {
		t.Fatal(err)
	}
	wait := func(condition, path string) (string, *verbError) {
		d.setApprovalPeer(as(w.ID, "person"))
		out, verr := callHandler(d, "wait-for", map[string]any{"condition": condition, "path": path, "pattern": "marker", "timeout": 500})
		if verr != nil {
			return "", verr
		}
		return string(mustJSON(out)), nil
	}

	setGrantsAsPerson(t, d, w.ID, "read", "files")
	if got, verr := wait("file", filepath.Join(inside, "f")); verr != nil || !strings.Contains(got, "marker of project") {
		t.Fatalf("a file in the folder of the pane: %s, %v", got, verr)
	}
	for _, path := range []string{filepath.Join(outside, "f"), filepath.Join(inside, "link"), filepath.Join(inside, "..", "private", "f"), filepath.Join(outside, "none")} {
		if got, verr := wait("file", path); verr == nil || verr.Code != ErrVerbForbidden {
			t.Errorf("%s: want a refusal, got %s, %v", path, got, verr)
		}
	}
	setGrantsAsPerson(t, d, w.ID, "read", "files", "admin")
	if got, verr := wait("file", filepath.Join(outside, "f")); verr != nil || !strings.Contains(got, "marker of private") {
		t.Errorf("admin reaches each file: %s, %v", got, verr)
	}
}

func TestAConfinedFileWaitOpensNoSwappedFolder(t *testing.T) {
	dir := realPath(t.TempDir())
	inside, outside := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	for _, p := range []string{inside, outside} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "f"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(inside, "sub")); err != nil {
		t.Skip(err)
	}
	w := &fileWaiter{path: filepath.Join(inside, "sub", "f"), root: inside}
	if f, err := w.open(); err == nil {
		_ = f.Close()
		t.Fatal("the wait opened a file outside its folder")
	}
}
