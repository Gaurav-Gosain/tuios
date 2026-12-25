package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

// TestLiveProjectFolders: each project of a real daemon leads to its folder:
// a new one, one with a new name, one whose shell went to another folder, and
// all of them after the daemon started again. The daemon sends the path, and
// the panes have it too, which is where the app looks with an older daemon.
//
// The ways this can fail, written down first:
//   - the name of the folder goes out as a path ("tuios");
//   - a project that waits after a restart has no folder;
//   - the folder of another project opens.
func TestLiveProjectFolders(t *testing.T) {
	r, home := newFilesRig(t)
	want := map[string]string{}
	for _, name := range []string{"tuios", "renamed", "moved"} {
		dir := filepath.Join(home, "dev", name)
		if err := os.MkdirAll(filepath.Join(dir, "in "+name), 0o700); err != nil {
			t.Fatal(err)
		}
		want[name] = dir
	}
	r.run("new", "-d", "tuios", "--cwd", want["tuios"])
	r.run("new", "-d", "first", "--cwd", want["renamed"])
	r.run("rename-session", "first", "renamed")
	r.run("new", "-d", "moved", "--cwd", want["tuios"])
	r.run("send-text", "-s", "moved", "cd "+want["moved"])
	r.run("send-keys", "-s", "moved", "Enter")
	r.allowFiles(home)
	for _, when := range []string{"running", "after a restart"} {
		t.Run(when, func(t *testing.T) {
			if when != "running" {
				r.run("kill-server")
				r.run("start-server")
			}
			b := r.app()
			defer stopAll(b)
			r.up(b, "SSH", 20*time.Second)
			s, err := b.openFiles(func() {})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			app := phone.New(b, phone.Hooks{}, phone.Settings{})
			for name, dir := range want {
				got, err := "", error(nil)
				if !waitFor(20*time.Second, func() bool { got, err = app.ProjectFolder("devbox", name, ""); return got == dir }) {
					t.Errorf("%s: the folder is %q, %v, want %q", name, got, err, dir)
					continue
				}
				f, err := s.Open("devbox", got, 0, false)
				if err != nil || len(f.Entries) != 1 || f.Entries[0].Name != "in "+name {
					t.Errorf("%s: %v, %+v", name, err, f)
				}
				for _, ss := range b.Snapshot().Machines[0].State.Sessions {
					if ss.Name != name || name == "moved" || ss.Folder() == dir {
						continue
					}
					if ss.Folder() == "" {
						t.Logf("%s: this daemon sends no folder in the list", name)
						continue
					}
					t.Errorf("%s: the list says %+v", name, ss)
				}
			}
		})
	}
}
