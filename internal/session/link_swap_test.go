package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/filetrash"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
)

type swapFixture struct {
	d    *Daemon
	cs   *connState
	home string
}

func newSwapFixture(t *testing.T) swapFixture {
	t.Helper()
	home := realPath(t.TempDir())
	t.Setenv("HOME", home)
	for _, name := range []string{"a", ".ssh", "real"} {
		if err := os.Mkdir(filepath.Join(home, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a/f", ".ssh/f", "g"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte("kept"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d := &Daemon{manager: NewManager()}
	d.SetLinkPolicies(map[string]config.HostConfig{"v": {Allow: []string{config.LinkAllowFiles}, FilesRoots: []string{home}}})
	return swapFixture{d, &connState{viaLink: true, linkPeer: "v", linkPeerSet: true}, home}
}

func (s swapFixture) path(name string) string { return filepath.Join(s.home, name) }

func (s swapFixture) open(t *testing.T, names ...string) fileFS {
	t.Helper()
	paths := make([]string, 0, len(names))
	for _, name := range names {
		paths = append(paths, s.path(name))
	}
	fsys, verr := s.d.linkWriteFS(s.cs, paths...)
	if verr != nil {
		t.Fatalf("setup: %v", verr)
	}
	t.Cleanup(fsys.Close)
	return fsys
}

func (s swapFixture) swap(t *testing.T) {
	t.Helper()
	if err := errors.Join(os.RemoveAll(s.path("a")), os.Symlink(".ssh", s.path("a"))); err != nil {
		t.Fatal(err)
	}
}

func (s swapFixture) wantUntouched(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(s.path(".ssh"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "f" {
		t.Errorf(".ssh holds %v, %v, want only its own file", entries, err)
	}
	if b, _ := os.ReadFile(s.path(".ssh/f")); string(b) != "kept" {
		t.Errorf("the file in .ssh holds %q", b)
	}
}

// TestALinkDoesNotWriteThroughASwappedFolder: a folder that was checked turns
// into a link to a folder of the deny list before the write. The path is
// resolved before the swap, or only after it.
func TestALinkDoesNotWriteThroughASwappedFolder(t *testing.T) {
	write := func(fsys fileFS, path string) error {
		f, err := openPart(fsys, path)
		if err != nil {
			return err
		}
		_, err = f.WriteString("new")
		return errors.Join(err, f.Close())
	}
	for name, op := range map[string]func(fsys fileFS, inA func(string) string, s swapFixture) error{
		"write":  func(fsys fileFS, inA func(string) string, _ swapFixture) error { return write(fsys, inA("new")) },
		"resume": func(fsys fileFS, inA func(string) string, _ swapFixture) error { return write(fsys, inA("f")) },
		"rename from": func(fsys fileFS, inA func(string) string, s swapFixture) error {
			return fsys.Rename(inA("f"), s.path("real/f"))
		},
		"rename to": func(fsys fileFS, inA func(string) string, s swapFixture) error {
			return fsys.Rename(s.path("g"), inA("g"))
		},
		"remove":      func(fsys fileFS, inA func(string) string, _ swapFixture) error { return fsys.Remove(inA("f")) },
		"remove all":  func(fsys fileFS, inA func(string) string, _ swapFixture) error { return fsys.RemoveAll(inA("f")) },
		"make folder": func(fsys fileFS, inA func(string) string, _ swapFixture) error { return fsys.MkdirAll(inA("d"), 0o700) },
		"mode":        func(fsys fileFS, inA func(string) string, _ swapFixture) error { return fsys.Chmod(inA("f"), 0o666) },
	} {
		for _, late := range []bool{false, true} {
			t.Run(name+map[bool]string{false: ", resolved before", true: ", resolved after"}[late], func(t *testing.T) {
				s := newSwapFixture(t)
				fsys := s.open(t, "a/f", "real/f")
				before := map[string]string{}
				for _, n := range []string{"new", "f", "g", "d"} {
					before[n] = fsys.confine(s.path(filepath.Join("a", n)))
				}
				s.swap(t)
				inA := func(n string) string {
					if late {
						return fsys.confine(s.path(filepath.Join("a", n)))
					}
					return before[n]
				}
				if err := op(fsys, inA, s); err == nil {
					t.Error("the change went through the swapped folder")
				} else if verr := fileError("write", "x", err); verr.Code != ErrVerbForbidden {
					t.Errorf("the error is %v, want %s", verr, ErrVerbForbidden)
				}
				s.wantUntouched(t)
			})
		}
	}
}

// TestALinkDoesNotWriteThroughASwappedRoot: the folder that a linked machine may
// write, or the folder that holds it, turns into a link after its path was
// resolved and before it is opened.
func TestALinkDoesNotWriteThroughASwappedRoot(t *testing.T) {
	for _, c := range []struct{ root, file string }{{"a", "a/f"}, {"a/new", "a/new/f"}, {"a/new/deep", "a/new/deep/f"}} {
		for _, swapped := range []bool{false, true} {
			t.Run(c.root+map[bool]string{false: ", ordinary", true: ", swapped"}[swapped], func(t *testing.T) {
				s := newSwapFixture(t)
				s.d.SetLinkPolicies(map[string]config.HostConfig{"v": {Allow: []string{config.LinkAllowFiles}, FilesRoots: []string{s.path(c.root)}}})
				rd := &realDirs{}
				rd.writeRoots(s.d, s.d.linkPolicy(s.cs))
				rd.path(s.path(c.file))
				if swapped {
					s.swap(t)
				}
				fsys, verr := s.d.linkWriteFSIn(s.cs, rd, s.path(c.file))
				if !swapped {
					if verr != nil {
						t.Fatal(verr)
					}
					defer fsys.Close()
					if _, err := fsys.Stat(s.path(c.root)); err != nil && c.root != "a" {
						t.Errorf("the folder was not made: %v", err)
					}
					return
				}
				if verr == nil {
					fsys.Close()
					t.Error("the swapped folder opened")
				} else if verr.Code != ErrVerbForbidden {
					t.Errorf("the error is %v, want %s", verr, ErrVerbForbidden)
				}
				s.wantUntouched(t)
			})
		}
	}
}

// TestAPaneFolderDoesNotOpenThroughALink: the folder of a pane is compared with
// the path it has now.
func TestAPaneFolderDoesNotOpenThroughALink(t *testing.T) {
	s := newSwapFixture(t)
	r, err := openRealDir(s.path("a"), false)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	s.swap(t)
	if r, err := openRealDir(s.path("a"), false); !errors.Is(err, pathroot.ErrLink) {
		t.Errorf("the swapped folder answered %v, %v", r, err)
	}
	if _, err := openRealDir(s.path("none"), false); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder that is not there answered %v", err)
	}
}

// TestACopyDoesNotFinishThroughASwappedFolder is the last step of a copy, of
// one file and of a tree.
func TestACopyDoesNotFinishThroughASwappedFolder(t *testing.T) {
	s := newSwapFixture(t)
	target := s.path("a/new")
	fsys := s.open(t, "a/new")
	f, err := openPart(fsys, fsys.confine(partPath(target, "p1")))
	if err != nil {
		t.Fatal(err)
	}
	pf := &treePending{rel: "new", p: target, fsys: fsys, f: f, confined: fsys.confine(partPath(target, "p1")), release: func() {}, done: func() {}}
	s.swap(t)
	for _, name := range []string{"new", "f"} {
		if err := os.WriteFile(s.path(".ssh/"+filepath.Base(partPath(name, "p1"))), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if ack, _ := pf.finish(t.Context(), "p1"); ack.Error == "" {
		t.Errorf("the copy finished: %+v", ack)
	}
	for _, conflict := range []string{"fail", "replace", "keep-both"} {
		if _, _, _, verr := commitPart(t.Context(), fsys, fsys.confine(s.path("a/f")), "p1", "", conflict, 0o644, 1, commitOpts{}); verr == nil {
			t.Errorf("commit with %s went through the swapped folder", conflict)
		}
	}
	for _, name := range []string{"new", "f"} {
		if err := os.Remove(s.path(".ssh/" + filepath.Base(partPath(name, "p1")))); err != nil {
			t.Errorf("the part file in .ssh is gone: %v", err)
		}
	}
	s.wantUntouched(t)
}

// TestALinkWritesThroughAnOrdinaryLink: a folder that is a link from the start
// works as before.
func TestALinkWritesThroughAnOrdinaryLink(t *testing.T) {
	s := newSwapFixture(t)
	if err := os.Symlink("real", s.path("shortcut")); err != nil {
		t.Fatal(err)
	}
	target := s.path("shortcut/sub/new")
	fsys := s.open(t, "shortcut/sub/new", "a/f")
	if err := fsys.MkdirAll(fsys.confineDir(filepath.Dir(target)), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := openPart(fsys, fsys.confine(partPath(target, "p1")))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("new")
	_ = f.Close()
	if _, _, _, verr := commitPart(t.Context(), fsys, fsys.confine(target), "p1", "", "fail", 0o644, 1, commitOpts{}); verr != nil {
		t.Fatal(verr)
	}
	if err := fsys.Rename(fsys.confine(target), fsys.confine(s.path("a/moved"))); err != nil {
		t.Error(err)
	}
	if err := fsys.Remove(fsys.confine(s.path("a/moved"))); err != nil {
		t.Error(err)
	}
}

// TestARecordingDoesNotStartInASwappedFolder is the whole call of a linked
// machine: record-pane waits while the folder is swapped.
func TestARecordingDoesNotStartInASwappedFolder(t *testing.T) {
	s := newSwapFixture(t)
	d, sp := startTestDaemon(t)
	_, a, _ := twoWindowSession(t, d, "work")
	d.SetLinkPolicies(map[string]config.HostConfig{"v": {Allow: []string{config.LinkAllowList, config.LinkAllowFiles}, FilesRoots: []string{s.home}}})
	c := dialLink(t, sp)
	result(t, linkPeer(t, c, "v"))
	d.recordings.mu.Lock()
	done := make(chan map[string]any, 1)
	go func() {
		done <- callP(c, t, "record-pane", map[string]any{"session": "work", "window": a, "out": s.path("a/x.cast")})
	}()
	select {
	case r := <-done:
		d.recordings.mu.Unlock()
		t.Fatalf("setup: record-pane did not wait: %v", r)
	case <-time.After(time.Second):
	}
	s.swap(t)
	d.recordings.mu.Unlock()
	mustRefuse(t, <-done, ErrVerbForbidden, "record-pane into a swapped folder")
	s.wantUntouched(t)
}

// TestAPaneLogDoesNotRotateIntoASwappedFolder: the log of a linked machine is
// full after the folder is swapped.
func TestAPaneLogDoesNotRotateIntoASwappedFolder(t *testing.T) {
	s := newSwapFixture(t)
	for _, swapped := range []bool{false, true} {
		fsys := s.open(t, "a/log")
		pp := &panePipe{kind: pipeKindFile, path: s.path("a/log"), fsys: fsys, file: fsys.confine(s.path("a/log")), maxBytes: 4, keep: 2}
		f, err := openPart(fsys, pp.file)
		if err != nil {
			t.Fatal(err)
		}
		pp.f = f
		if swapped {
			s.swap(t)
			if err := os.WriteFile(s.path(".ssh/log"), []byte("kept"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		err = pp.write([]byte(strings.Repeat("x", 10)))
		if swapped != (err != nil) {
			t.Errorf("swapped %v: the rotation answered %v", swapped, err)
		}
		if b, _ := os.ReadFile(s.path("a/log.1")); !swapped && string(b) != "xxxx" {
			t.Errorf("the old log holds %q", b)
		}
	}
	if b, _ := os.ReadFile(s.path(".ssh/log")); string(b) != "kept" {
		t.Errorf("the log in .ssh holds %q", b)
	}
	if err := os.Remove(s.path(".ssh/log")); err != nil {
		t.Error(err)
	}
	s.wantUntouched(t)
}

// TestTheTrashDoesNotFollowASwappedFolder: the folder turns into a link after
// file-trash or file-untrash checked the path, and before the move. An ordinary
// link and a call of the person work.
func TestTheTrashDoesNotFollowASwappedFolder(t *testing.T) {
	if !filetrash.Available() {
		t.Skip("this system has no trash")
	}
	trash := func(t *testing.T) string {
		dir, prev := filepath.Join(t.TempDir(), "Trash"), filetrash.DirFunc
		filetrash.DirFunc = func() (string, error) { return dir, nil }
		t.Cleanup(func() { filetrash.DirFunc = prev })
		return dir
	}
	swapFirst := func(s swapFixture, open filetrash.Open, at int) filetrash.Open {
		calls := 0
		return func(path string, do func(*os.Root, string) error) error {
			return open(path, func(dir *os.Root, name string) error {
				if calls++; calls == at {
					s.swap(t)
				}
				return do(dir, name)
			})
		}
	}
	for _, at := range []int{1, 2} {
		t.Run("trash", func(t *testing.T) {
			dir, s := trash(t), newSwapFixture(t)
			got, err := filetrash.PutUndoable([]string{s.path("a/f")}, time.Now(), swapFirst(s, s.d.trashOpen(s.cs), at))
			if err == nil || len(got) != 0 {
				t.Errorf("swap %d: the trash took %v, %v", at, got, err)
			}
			if left, _ := os.ReadDir(filepath.Join(dir, "info")); len(left) != 0 {
				t.Errorf("the trash keeps a record of a file it did not take: %v", left)
			}
			s.wantUntouched(t)
		})
		t.Run("untrash", func(t *testing.T) {
			trash(t)
			s := newSwapFixture(t)
			got, err := filetrash.PutUndoable([]string{s.path("a/f")}, time.Now(), s.d.trashOpen(s.cs))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(s.path(".ssh/f")); err != nil {
				t.Fatal(err)
			}
			if err := filetrash.Restore(got[0].File, got[0].From, swapFirst(s, s.d.trashOpen(s.cs), at)); err == nil {
				t.Errorf("swap %d: the file came back through the swapped folder", at)
			}
			if left, _ := os.ReadDir(s.path(".ssh")); len(left) != 0 {
				t.Errorf(".ssh holds %v", left)
			}
			if _, err := os.Stat(got[0].File); err != nil {
				t.Errorf("the file is no longer in the trash: %v", err)
			}
		})
	}
	for name, viaLink := range map[string]bool{"ordinary link": true, "person": false} {
		t.Run(name, func(t *testing.T) {
			trash(t)
			s := newSwapFixture(t)
			s.cs.viaLink = viaLink
			if err := errors.Join(os.Symlink("real", s.path("shortcut")), os.WriteFile(s.path("real/f"), []byte("mine"), 0o600)); err != nil {
				t.Fatal(err)
			}
			path := s.path("shortcut/f")
			out, verr := s.d.verbFileTrash(s.cs, mustJSON(map[string]any{"paths": []string{path}}))
			if verr != nil {
				t.Fatal(verr)
			}
			if _, err := os.Lstat(s.path("real/f")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the file is still there: %v", err)
			}
			item := out.(map[string]any)["trashed"].([]filetrash.Item)[0]
			if _, verr := s.d.verbFileUntrash(s.cs, mustJSON(map[string]any{"file": item.File, "to": path})); verr != nil {
				t.Fatal(verr)
			}
			if b, _ := os.ReadFile(s.path("real/f")); string(b) != "mine" {
				t.Errorf("the file came back with %q", b)
			}
		})
	}
}
