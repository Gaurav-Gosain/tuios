package session

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func homeCopyDaemon(t *testing.T, root string) (*Daemon, *connState, string) {
	t.Helper()
	home := realPath(t.TempDir())
	t.Setenv("HOME", home)
	for _, name := range []string{".ssh", "Documents/sub", ".config", ".local/share", "Library", "dev"} {
		if err := os.MkdirAll(filepath.Join(home, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d := &Daemon{manager: NewManager(), ctx: t.Context()}
	d.transfers = &transferManager{d: d, jobs: map[string]*transferJob{}, running: make(chan struct{}, 1)}
	d.SetLinkPolicies(map[string]config.HostConfig{"v": {Allow: []string{config.LinkAllowFiles}, FilesRoots: []string{root}, FilesMinFree: "1KiB"}})
	return d, &connState{viaLink: true, linkPeer: "v", linkPeerSet: true}, home
}

func copyOneFile(d *Daemon, cs *connState, path, data string) *verbError {
	return copyOneFileAs(d, cs, path, data, "replace")
}

func copyOneFileAs(d *Daemon, cs *connState, path, data, conflict string) *verbError {
	if _, verr := d.verbOpenFileStream(cs, mustJSON(map[string]any{"path": path, "mode": "write", "length": len(data), "part_id": "ab"})); verr != nil {
		return verr
	}
	near, far := net.Pipe()
	cs.conn = near
	done := make(chan struct{})
	go func() {
		defer close(done)
		cs.takeover(bufio.NewReader(near))
	}()
	go func() { _, _ = far.Write([]byte(data)) }()
	line, err := bufio.NewReader(far).ReadString('\n')
	_ = far.Close()
	<-done
	if err != nil || strings.Contains(line, "error") {
		return newVerbError(ErrVerbInternal, line)
	}
	sum := sha256.Sum256([]byte(data))
	_, verr := d.verbFileCommit(cs, mustJSON(map[string]any{"path": path, "part_id": "ab", "sha256": hex.EncodeToString(sum[:]), "conflict": conflict}))
	return verr
}

func copyTree(t *testing.T, d *Daemon, cs *connState, root, rel, data string) string {
	t.Helper()
	if _, verr := d.verbOpenTreeStream(cs, mustJSON(map[string]any{"root": root, "mode": "write", "part_id": "cd"})); verr != nil {
		return verr.Message
	}
	sum := sha256.Sum256([]byte(data))
	var in, out bytes.Buffer
	err := errors.Join(
		writeTreeLine(&in, treeHeader{Rel: filepath.ToSlash(filepath.Dir(rel)), Kind: "dir"}),
		writeTreeLine(&in, treeHeader{Rel: rel, Kind: "file", Size: int64(len(data)), Perm: 0o644}))
	in.WriteString(data)
	err = errors.Join(err, writeTreeLine(&in, treeTrailer{SHA256: hex.EncodeToString(sum[:])}), writeTreeLine(&in, treeHeader{End: true}))
	if err != nil {
		t.Fatal(err)
	}
	if err := serveTreeWrite(t.Context(), d, access{cs: cs}, root, "cd", bufio.NewReader(&in), &out); err != nil {
		return err.Error()
	}
	if strings.Contains(out.String(), "error") {
		return out.String()
	}
	return ""
}

// TestALinkCopiesIntoAFolderThatHoldsAProtectedOne: a linked machine may write
// in a folder such as ~ or ~/.config. That a protected folder is in it does not
// matter.
func TestALinkCopiesIntoAFolderThatHoldsAProtectedOne(t *testing.T) {
	for _, c := range []struct{ root, dir string }{
		{"~", "."}, {"~", "Documents"}, {"~", "Documents/sub"}, {"~", ".config"}, {"~", ".local/share"}, {"~", "Library"}, {"~", "dev"},
		{"~/Documents", "Documents"}, {"~/.config", ".config"}, {"~/dev", "dev"},
	} {
		t.Run(c.root+" "+c.dir, func(t *testing.T) {
			d, cs, home := homeCopyDaemon(t, c.root)
			dir := filepath.Join(home, c.dir)
			one, moved := filepath.Join(dir, "one.txt"), filepath.Join(dir, "moved.txt")
			if verr := copyOneFile(d, cs, one, "one"); verr != nil {
				t.Errorf("copy a file: %v", verr)
			}
			if b, _ := os.ReadFile(one); string(b) != "one" {
				t.Errorf("the file holds %q", b)
			}
			if msg := copyTree(t, d, cs, dir, "new/two.txt", "two"); msg != "" {
				t.Errorf("copy a folder: %s", msg)
			}
			if b, _ := os.ReadFile(filepath.Join(dir, "new/two.txt")); string(b) != "two" {
				t.Errorf("the file of the folder holds %q", b)
			}
			fsys, verr := d.linkWriteFS(cs, one)
			if verr != nil {
				t.Fatal(verr)
			}
			defer fsys.Close()
			f, err := fsys.OpenFile(dir, os.O_RDONLY, 0)
			if err != nil {
				t.Errorf("the folder does not open for its fsync: %v", err)
			} else {
				_ = f.Close()
			}
			if _, verr := d.verbFileMkdir(cs, mustJSON(map[string]any{"path": filepath.Join(dir, "made/deep")})); verr != nil {
				t.Errorf("make a folder: %v", verr)
			}
			if _, verr := d.verbFileRename(cs, mustJSON(map[string]any{"from": one, "to": moved})); verr != nil {
				t.Errorf("rename: %v", verr)
			}
			if _, verr := d.verbFileRemove(cs, mustJSON(map[string]any{"path": moved})); verr != nil {
				t.Errorf("remove: %v", verr)
			}
		})
	}
}

// TestALinkDoesNotChangeAProtectedFolder: looking at a folder that holds a
// protected one is allowed, and a change of it is not. A refusal names the
// reason, and names a link only when there is one.
func TestALinkDoesNotChangeAProtectedFolder(t *testing.T) {
	d, cs, home := homeCopyDaemon(t, "~")
	in := func(name string) string { return filepath.Join(home, name) }
	fsys, verr := d.linkWriteFS(cs, in("dev/f"))
	if verr != nil {
		t.Fatal(verr)
	}
	defer fsys.Close()
	stat := func(path string) error { _, err := fsys.Stat(path); return err }
	if err := stat(in(".config")); err != nil {
		t.Errorf("look at .config: %v", err)
	}
	for name, err := range map[string]error{
		"look in .ssh":       stat(in(".ssh")),
		"make in .ssh":       fsys.MkdirAll(in(".ssh/new"), 0o700),
		"mode of .config":    fsys.Chmod(in(".config"), 0o777),
		"rename of .config":  fsys.Rename(in(".config"), in("dev/x")),
		"rename onto Docs":   fsys.Rename(in("dev"), in("Documents")),
		"remove .local":      fsys.RemoveAll(in(".local")),
		"remove one .config": fsys.Remove(in(".config")),
	} {
		if err == nil {
			t.Errorf("%s: not refused", name)
			continue
		}
		if verr := fileError("write", "x", err); verr.Code != ErrVerbForbidden || !strings.Contains(verr.Message, "protected") || strings.Contains(verr.Message, "goes through a link") {
			t.Errorf("%s: the refusal is %v", name, verr)
		}
	}
	if err := os.Symlink("nowhere", in("dev/dangling")); err != nil {
		t.Fatal(err)
	}
	if _, verr := d.verbFileMkdir(cs, mustJSON(map[string]any{"path": in("dev/dangling/x")})); verr == nil || !strings.Contains(verr.Message, "leads nowhere") {
		t.Errorf("a folder under a link that leads nowhere: %v", verr)
	}
}
