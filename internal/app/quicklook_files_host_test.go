package app

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

func TestFilesQuickLookListsTheSelectedMachine(t *testing.T) {
	const dir = "/studio/takes"
	previous := readDirFunc
	t.Cleanup(func() { readDirFunc = previous })
	readDirFunc = func(string, int) ([]os.DirEntry, bool, error) {
		t.Fatal("The preview tried to list a local folder")
		return nil, false, nil
	}
	for _, offline := range []bool{false, true} {
		m := &OS{Width: 120, Height: 30}
		m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
		s := m.filesCur()
		s.host, s.Dir = "build", "/studio"
		s.Entries = []fileEntry{{Name: "takes", Dir: true}}
		m.filesRebuild()
		m.transfers.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
			if verb != "file-list" || p["host"] != "build" || p["dir"] != dir {
				t.Fatalf("Got %q %+v", verb, p)
			}
			if offline {
				return nil, errors.New("offline")
			}
			return json.RawMessage(`{"entries":[{"kind":"file","name":"linked.txt"}],"total":1}`), nil
		}
		cmd := m.FilesToggleLook()
		if cmd == nil || m.quickLook.target.host != "build" || !m.quickLook.target.dir {
			t.Fatal("Expected a folder preview on build")
		}
		r := cmd().(quickLookMsg).res
		if offline {
			if r.kind != "error" || len(r.folder.Entries) > 0 {
				t.Errorf("Offline build shows %+v", r.folder)
			}
		} else if r.kind != "dir" || len(r.folder.Entries) != 1 || r.folder.Entries[0].Name != "linked.txt" {
			t.Errorf("Build shows %+v", r.folder)
		}
	}
}
