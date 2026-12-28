package main

import (
	"bytes"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
)

func newFilesRig(t *testing.T) (r *touchRig, home string) {
	t.Helper()
	for _, name := range []string{"GOMODCACHE", "GOCACHE"} {
		out, err := exec.Command("go", "env", name).Output()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(name, strings.TrimSpace(string(out)))
	}
	tmp, err := os.MkdirTemp("", "tf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	if home, err = filepath.EvalSymlinks(tmp); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	r = newTouchRig(t, "list")
	return r, home
}

func (r *touchRig) allowFiles(roots ...string) {
	r.t.Helper()
	config := "[hosts.phone]\npair = \"" + rigPair + "\"\nallow = [\"list\", \"files\"]\nfiles_roots = [\"" + strings.Join(roots, "\", \"") + "\"]\n"
	if err := os.WriteFile(filepath.Join(r.dir, "con", "tuios", "config.toml"), []byte(config), 0o600); err != nil {
		r.t.Fatal(err)
	}
	r.run("config", "apply")
}

func relOf(list []files.Entry) []string {
	var got []string
	for _, e := range list {
		got = append(got, e.Rel)
	}
	return got
}

func copyOf(s *files.Store, id string) files.Copy {
	for _, c := range s.Copies() {
		if c.ID == id {
			return c
		}
	}
	return files.Copy{}
}

// TestLiveFiles: the app finds, shows and copies files of a real daemon over
// SSH and over tuios://. A copy goes on where it stopped after the app was in
// the background and after a restart of the app.
func TestLiveFiles(t *testing.T) {
	r, home := newFilesRig(t)
	proj, inbox := filepath.Join(home, "proj"), filepath.Join(home, "inbox")
	big := make([]byte, 48<<20)
	src := rand.NewChaCha8([32]byte{1})
	_, _ = src.Read(big)
	for name, data := range map[string][]byte{
		"proj/readme.md": []byte("# Hello\n"), "proj/sub/token_test.go": []byte("package sub\n"), "proj/big.bin": big, "inbox/old.txt": []byte("old"),
	} {
		p := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "init", "-q", proj).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	all := func(via string) {
		t.Run(via, func(t *testing.T) {
			old := r.t
			r.t = t
			defer func() { r.t = old }()
			r.allow("list")
			r.run("config", "apply")
			b := r.app()
			defer func() { stopAll(b) }()
			r.up(b, via, 20*time.Second)
			s, err := b.openFiles(func() {})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { s.Close() }()
			if f, err := s.Open("devbox", proj, 0, false); err != nil || f.Access == nil || f.Access.Files {
				t.Fatalf("open without the right: %v, %+v", err, f)
			}
			_, err = s.View("devbox", filepath.Join(proj, "readme.md"), 1, 800)
			if p := files.Explain("devbox", err); err == nil || p.Right != "files" {
				t.Fatalf("view without the right: %v, %+v", err, p)
			}
			r.allowFiles(inbox)
			f, err := s.Open("devbox", proj, 0, false)
			if err != nil || f.Total != 3 || f.Access == nil || f.Access.Write || !f.Entries[0].Folder() {
				t.Fatalf("open: %v, %+v", err, f)
			}
			if f, err := s.Open("devbox", inbox, 0, false); err != nil || !f.Access.Write {
				t.Fatalf("open the inbox: %v, %+v", err, f)
			}
			found, err := s.Find("devbox", proj, files.ByName, "token test", false)
			if err != nil || !slices.Equal(relOf(found.Entries), []string{"sub/token_test.go"}) || found.OneFolder {
				t.Fatalf("find: %v, %+v", err, found)
			}
			if found, err = s.Find("devbox", proj, files.Recent, "", false); err != nil || len(found.Entries) != 3 {
				t.Fatalf("recent: %v, %q", err, relOf(found.Entries))
			}
			found, err = s.Find("devbox", proj, files.Changed, "", false)
			if err != nil || len(found.Entries) != 3 || found.Entries[0].Git != "untracked" {
				t.Fatalf("changed: %v, %+v", err, found)
			}
			if v, err := s.View("devbox", filepath.Join(proj, "readme.md"), 1, 800); err != nil || v.Kind != "text" || v.Text != "# Hello\n" {
				t.Fatalf("view: %v, %+v", err, v)
			}
			gone, err := s.Trash("devbox", filepath.Join(inbox, "old.txt"))
			if err != nil || len(gone) != 1 {
				t.Fatalf("trash: %v, %+v", err, gone)
			}
			if _, err := os.Stat(filepath.Join(inbox, "old.txt")); err == nil {
				t.Fatal("the file is not in the trash")
			}
			if err := s.Untrash("devbox", gone); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Trash("devbox", filepath.Join(proj, "readme.md")); err == nil {
				t.Fatal("the machine let the device remove a file outside its folders")
			}

			c, err := s.Get("devbox", filepath.Join(proj, "big.bin"), files.ToSave)
			if err != nil {
				t.Fatal(err)
			}
			moving := func() bool { c = copyOf(s, c.ID); return c.Done >= 4<<20 || c.Ended() }
			if !waitFor(20*time.Second, moving) || c.Ended() {
				t.Fatalf("the copy does not move: %+v", c)
			}
			b.mu.Lock()
			b.away = true
			b.mu.Unlock()
			b.pause()
			if !waitFor(20*time.Second, func() bool { return copyOf(s, c.ID).State == "waiting" }) {
				t.Fatalf("in the background the copy is %+v", copyOf(s, c.ID))
			}
			s.Close()
			b.SetAway(false)
			r.up(b, via, 20*time.Second)
			if s, err = b.openFiles(func() {}); err != nil {
				t.Fatal(err)
			}
			s.Wake()
			if !waitFor(40*time.Second, func() bool { c = copyOf(s, c.ID); return c.Ended() }) || !c.Ready() {
				t.Fatalf("the copy did not end: %+v", c)
			}
			if c.ResumedFrom == 0 {
				t.Errorf("the copy started again from the start: %+v", c)
			}
			here, err := s.Pack(c)
			if err != nil || filepath.Base(here) != "big.bin" {
				t.Fatalf("pack: %q, %v", here, err)
			}
			if got, err := os.ReadFile(here); err != nil || !bytes.Equal(got, big) {
				t.Fatalf("the copy differs: %v, %d bytes", err, len(got))
			}
			s.MarkTaken(c.ID)
			if copyOf(s, c.ID).Ready() {
				t.Error("a saved copy still waits for the person")
			}
			s.Clear(c.ID)
			if _, err := os.Stat(here); err == nil {
				t.Error("the file stays on the device after the copy leaves the list")
			}

			if _, err := s.Take(r.dir, filepath.Join(r.dir, "machines.json")); err == nil {
				t.Error("the app shared its own file")
			}
			shared := t.TempDir()
			var from []string
			for _, name := range []string{"a.txt", "b.txt", "2/a.txt"} {
				from = append(from, filepath.Join(shared, name))
				if err := os.MkdirAll(filepath.Dir(from[len(from)-1]), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(from[len(from)-1], []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			taken, err := s.Take(r.dir, from...)
			if err != nil || len(taken) != 3 {
				t.Fatalf("take: %v, %+v", err, taken)
			}
			given, err := s.Give(files.Agent{Machine: "devbox", Session: "qa", Window: "1"}, "read them", taken)
			if err != nil {
				t.Fatal(err)
			}
			var paths []string
			if !waitFor(20*time.Second, func() bool { _, p, ok := s.Given(given[0].Group); paths = p; return ok }) {
				t.Fatalf("the agent does not get the files: %+v", s.Copies())
			}
			if len(paths) != 3 {
				t.Errorf("the agent gets %q", paths)
			}
			for i, p := range paths {
				if got, err := os.ReadFile(p); err != nil || !strings.HasSuffix(from[i], "/"+string(got)) {
					t.Errorf("%s: %q, %v", p, got, err)
				}
			}

			odd := []string{"../../out side.txt", "Büro $(touch x) 'q'.txt", "../../out side.txt"}
			for i, name := range odd {
				if err := os.WriteFile(from[i], []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if taken, err = s.Take(r.dir, from...); err != nil {
				t.Fatal(err)
			}
			for i := range taken {
				taken[i].Name = odd[i]
			}
			kept, err := s.Keep(taken)
			if err != nil {
				t.Fatal(err)
			}
			carried := func() (got []files.Copy) {
				for _, c := range s.Copies() {
					if c.Group == "m1" && c.Complete() {
						got = append(got, c)
					}
				}
				return got
			}
			agent := files.Agent{Machine: "devbox", Session: "qa", Window: "1"}
			if err := s.Carry(agent, "m1", kept); err != nil {
				t.Fatal(err)
			}
			if !waitFor(20*time.Second, func() bool { return len(carried()) == len(kept) }) {
				t.Fatalf("the files of the message are %+v", s.Copies())
			}
			for _, c := range carried() {
				i := slices.IndexFunc(kept, func(f files.Taken) bool { return s.Local(f.Path) == c.Src.Path })
				if i < 0 {
					t.Fatalf("a copy of another file: %+v", c)
				}
				if got, err := os.ReadFile(c.Final); err != nil || string(got) != odd[i] {
					t.Errorf("%s: %q, %v", c.Final, got, err)
				}
				if filepath.Dir(c.Final) != filepath.Dir(carried()[0].Final) || strings.HasPrefix(c.Final, home+"/proj") {
					t.Errorf("a file left the folder of the message: %s", c.Final)
				}
			}
			if err := s.Carry(agent, "m1", kept); err != nil || len(carried()) != len(kept) {
				t.Errorf("a second try copies again: %v, %+v", err, carried())
			}
			s.Carried("m1", kept)
			if len(carried()) != 0 {
				t.Errorf("the copies of a sent message stay: %+v", carried())
			}
			if _, err := os.Stat(s.Local(kept[0].Path)); err == nil {
				t.Error("the file of a sent message stays on the device")
			}

			two, err := s.Between("devbox", filepath.Join(proj, "readme.md"), "devbox", "")
			if err != nil {
				t.Fatal(err)
			}
			if !waitFor(20*time.Second, func() bool { return copyOf(s, two.ID).Ended() }) || !copyOf(s, two.ID).Complete() {
				t.Errorf("a copy to the folder of the machine is %+v", copyOf(s, two.ID))
			}
			if got, err := os.ReadFile(filepath.Join(inbox, "readme.md")); err != nil || string(got) != "# Hello\n" {
				t.Errorf("the copy in the folder of the machine: %q, %v", got, err)
			}

			if err := os.WriteFile(from[0], []byte("new"), 0o600); err != nil {
				t.Fatal(err)
			}
			if taken, err = s.Take(r.dir, from[0]); err != nil {
				t.Fatal(err)
			}
			put, err := s.Put("devbox", proj, taken)
			if err != nil {
				t.Fatal(err)
			}
			if !waitFor(20*time.Second, func() bool { return copyOf(s, put[0].ID).Ended() }) || copyOf(s, put[0].ID).State != "failed" {
				t.Errorf("a copy outside the folders is %+v", copyOf(s, put[0].ID))
			}
			if _, err := os.Stat(filepath.Join(proj, "a.txt")); err == nil {
				t.Error("the machine took a file outside its folders")
			}
			if _, err := os.Stat(taken[0].Path); err != nil {
				t.Errorf("the file of the failed copy is lost: %v", err)
			}
			if why := files.Why(copyOf(s, put[0].ID)).Text; why != "This folder takes no files from this device." {
				t.Errorf("the failed copy says %q", why)
			}
			if err := s.Elsewhere(put[0].ID, "devbox", inbox); err != nil {
				t.Fatal(err)
			}
			if !waitFor(20*time.Second, func() bool { return s.Copies()[0].Ended() }) || !s.Copies()[0].Complete() || copyOf(s, put[0].ID).ID != "" {
				t.Errorf("the copy to another folder is %+v", s.Copies())
			}
			if got, err := os.ReadFile(filepath.Join(inbox, "a.txt")); err != nil || string(got) != "new" {
				t.Errorf("the copy in another folder: %q, %v", got, err)
			}
			if err := os.WriteFile(from[0], []byte("newer"), 0o600); err != nil {
				t.Fatal(err)
			}
			if taken, err = s.Take(r.dir, from[0]); err != nil {
				t.Fatal(err)
			}
			if put, err = s.Put("devbox", inbox, taken); err != nil {
				t.Fatal(err)
			}
			if !waitFor(20*time.Second, func() bool { return copyOf(s, put[0].ID).State == "conflict" }) {
				t.Fatalf("a file with the same name gives %+v", copyOf(s, put[0].ID))
			}
			if err := s.Answer(put[0].ID, "keep-both"); err != nil {
				t.Fatal(err)
			}
			if !waitFor(20*time.Second, func() bool { return copyOf(s, put[0].ID).Complete() }) {
				t.Fatalf("after the answer the copy is %+v", copyOf(s, put[0].ID))
			}
			if got, err := os.ReadFile(filepath.Join(inbox, "a.txt")); err != nil || string(got) != "new" {
				t.Errorf("the first file is %q, %v", got, err)
			}
			for _, name := range []string{"a.txt", filepath.Base(copyOf(s, put[0].ID).Final)} {
				if err := os.Remove(filepath.Join(inbox, name)); err != nil {
					t.Error(err)
				}
			}
		})
	}
	all("SSH")
	r.serveTRP()
	r.learn()
	all("tuios://")
}
