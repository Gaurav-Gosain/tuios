package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFileCopyMatrix(t *testing.T) {
	write := []string{"files", "write"}
	project := []string{"~/dev"}
	for _, tc := range []struct {
		name                          string
		human                         bool
		allow, roots, read            []string
		receive, dev, hidden, outside bool
	}{
		{"person", true, write, nil, nil, true, true, true, true},
		{"program", false, write, nil, nil, true, true, false, false},
		{"open", false, []string{"files", "open"}, nil, nil, true, true, false, false},
		{"files alone", true, []string{"files"}, nil, nil, true, false, false, false},
		{"selected", true, write, project, nil, false, true, false, false},
		{"empty", true, write, []string{}, nil, false, false, false, false},
		{"pairing", true, write, project, project, false, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, cs, home := homeCopyDaemon(t, "~")
			d.transfers.dir = realPath(t.TempDir())
			d.transfers.parts = newPartDirs()
			d.transfers.parts.path = filepath.Join(d.transfers.dir, "index")
			d.manager.SetSocketPath(filepath.Join(realPath(t.TempDir()), "daemon.sock"))
			d.dropKeepBytes = 1 << 20
			cs.linkHuman = tc.human
			d.SetLinkPolicies(map[string]config.HostConfig{"v": {Allow: tc.allow, FilesRoots: tc.roots, FilesReadRoots: tc.read, FilesMinFree: "1KiB"}})
			drop, verr := d.verbFileDropDir(cs, mustJSON(map[string]any{}))
			if verr != nil {
				t.Fatal(verr)
			}
			for dir, want := range map[string]bool{
				filepath.Join(home, "Downloads/tuios"): tc.receive,
				filepath.Join(home, "dev"):             tc.dev,
				filepath.Join(home, ".config/nvim"):    tc.hidden,
				realPath(t.TempDir()):                  tc.outside,
				drop.(map[string]any)["dir"].(string):  true,
			} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(dir, "report")
				err := copyOneFile(d, cs, path, "copy")
				b, readErr := os.ReadFile(path)
				if want && (err != nil || string(b) != "copy") || !want && (err == nil || !os.IsNotExist(readErr)) {
					t.Errorf("%s: want copy %v, got %q, %v, %v", dir, want, b, err, readErr)
				}
				if tc.read != nil && (d.checkLinkRead(cs, path) == nil) != want {
					t.Errorf("read %s: want %v", dir, want)
				}
			}
		})
	}
}

func TestFileCallerWithoutProof(t *testing.T) {
	d, _, _ := defaultCopyDaemon(t)
	for _, cs := range []*connState{nil, {}, {viaLink: true}, {peerUnread: true}, {paneOnly: true}} {
		if d.fileCaller(cs, nil) {
			t.Fatal("expected the program policy")
		}
	}
}
