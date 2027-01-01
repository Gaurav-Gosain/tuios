package session

import (
	"bufio"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func defaultCopyDaemon(t *testing.T) (*Daemon, *connState, string) {
	t.Helper()
	d, cs, home := homeCopyDaemon(t, "~")
	d.SetLinkPolicies(map[string]config.HostConfig{"v": {Allow: []string{"files", "write"}, FilesMinFree: "1KiB"}})
	d.transfers.dir = realPath(t.TempDir())
	d.transfers.parts = newPartDirs()
	d.transfers.parts.path = filepath.Join(d.transfers.dir, "index")
	return d, cs, home
}

func TestFilePolicyDefaults(t *testing.T) {
	d, cs, home := defaultCopyDaemon(t)
	for _, name := range []string{"top", "dev/.github/workflow", "dev/.env"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(home, name)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := copyOneFile(d, cs, filepath.Join(home, name), "first"); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, tc := range []struct{ conflict, data, top, beside string }{
		{"keep-both", "second", "first", "second"},
		{"replace", "third", "third", "second"},
	} {
		if err := copyOneFileAs(d, cs, filepath.Join(home, "top"), tc.data, tc.conflict); err != nil {
			t.Fatal(err)
		}
		top, _ := os.ReadFile(filepath.Join(home, "top"))
		beside, _ := os.ReadFile(filepath.Join(home, "top 2"))
		if string(top) != tc.top || string(beside) != tc.beside {
			t.Fatalf("%s: top %q, top 2 %q", tc.conflict, top, beside)
		}
	}
	if err := os.Symlink(filepath.Join(home, ".config"), filepath.Join(home, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".config/file", ".hidden", "dev/.Git/config", "dev/.g\u200bit/hooks/post", "alias/file", "dev/../.ssh/key"} {
		f, err := d.linkWriteFS(cs, filepath.Join(home, name))
		f.Close()
		if err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	outside := filepath.Join(realPath(t.TempDir()), "file")
	f, err := d.linkWriteFS(cs, outside)
	f.Close()
	if err == nil {
		t.Error("accepted a path outside home")
	}
	cs.linkHuman = true
	for _, path := range []string{outside, filepath.Join(home, ".config", "file")} {
		if err := copyOneFile(d, cs, path, "human"); err != nil {
			t.Fatal(path, err)
		}
	}
	for _, tc := range []struct {
		allow, roots []string
		folder       string
	}{
		{[]string{"files", "write"}, nil, "Downloads"},
		{[]string{"files", "open"}, nil, "Downloads"},
		{[]string{"files"}, nil, "Downloads/tuios"},
		{[]string{"files", "write"}, []string{"~/dev"}, "dev"},
		{[]string{"files", "write"}, []string{}, ""},
	} {
		d.SetLinkPolicies(map[string]config.HostConfig{"v": {Allow: tc.allow, FilesRoots: tc.roots}})
		got, err := d.receiveFolder(cs)
		if tc.folder == "" {
			if err == nil {
				t.Errorf("empty roots received at %s", got)
			}
		} else if err != nil || got != filepath.Join(home, tc.folder) {
			t.Errorf("%v: got %s, %v", tc, got, err)
		}
	}
}

func TestProtectedCopy(t *testing.T) {
	d, cs, home := defaultCopyDaemon(t)
	cs.linkHuman = true
	path := filepath.Join(home, ".ssh", "example")
	approved := d.protectedFile(cs, path)
	if approved == "" {
		t.Fatal("no confirmation offered")
	}
	if _, err := d.copyFS(access{cs: cs}, nil, path, "ab"); err == nil {
		t.Fatal("missing confirmation")
	}
	if _, err := d.preparePart(access{cs: cs}, nil, path+"2", "ab", approved); err == nil {
		t.Fatal("confirmation for a different file")
	}
	fsys, verr := d.preparePart(access{cs: cs}, nil, path, "ab", approved)
	if verr != nil {
		t.Fatal(verr)
	}
	defer fsys.Close()
	part := fsys.partName(path, "ab")
	if filepath.Dir(part) != filepath.Join(d.transfers.dir, "parts") {
		t.Fatalf("staging in %s", part)
	}
	f, err := openPart(fsys, part)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("example"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := commitPart(t.Context(), fsys, path, "ab", "", "replace", 0600, 0, commitOpts{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "example" {
		t.Fatalf("got %q", b)
	}
	cs.linkHuman = false
	if _, err := d.preparePart(access{cs: cs}, nil, path, "ab", approved); err == nil {
		t.Fatal("confirmation without a person")
	}
}

func TestFilePolicyLinkedHome(t *testing.T) {
	d, cs, home := defaultCopyDaemon(t)
	alias := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(home, alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", alias)
	if err := copyOneFile(d, cs, filepath.Join(alias, "dev", "example"), "file"); err != nil {
		t.Fatal(err)
	}
	if err := copyOneFile(d, cs, filepath.Join(alias, ".config", "example"), "file"); err == nil {
		t.Fatal("hidden folder")
	}
	root := filepath.Join(alias, "dev")
	if _, verr := d.verbFileMkdir(cs, mustJSON(map[string]any{"path": filepath.Join(root, "made")})); verr != nil {
		t.Fatal(verr)
	}
	if fi, err := os.Stat(filepath.Join(home, "dev", "made")); err != nil || !fi.IsDir() {
		t.Fatalf("the folder is not there: %v", err)
	}
	if _, verr := d.verbOpenTreeStream(cs, mustJSON(map[string]any{"root": root, "mode": "write", "part_id": "cd"})); verr != nil {
		t.Fatal(verr)
	}
	near, far := net.Pipe()
	cs.conn = near
	done := make(chan struct{})
	go func() {
		defer close(done)
		cs.takeover(bufio.NewReader(near))
	}()
	go func() {
		_ = writeTreeLine(far, treeHeader{Rel: "sub", Kind: "dir"})
		_ = writeTreeLine(far, treeHeader{End: true})
	}()
	answer, _ := io.ReadAll(far)
	<-done
	if fi, err := os.Stat(filepath.Join(home, "dev", "sub")); err != nil || !fi.IsDir() {
		t.Fatalf("the tree did not arrive: %v, answer %q", err, answer)
	}
}

func TestFilePolicyMount(t *testing.T) {
	stage, mount := t.TempDir(), t.TempDir()
	target := filepath.Join(mount, "new", "file")
	device := func(dir string) string {
		if dir == mount {
			return "external"
		}
		return "home"
	}
	if sameCopyVolume(target, stage, device) {
		t.Fatal("cannot rename a private part across volumes")
	}
	if !sameCopyVolume(filepath.Join(stage, "new", "file"), stage, device) {
		t.Fatal("missing folder on the same volume")
	}
}

func TestProtectedCopyAsksOncePerAttempt(t *testing.T) {
	d, cs, home := defaultCopyDaemon(t)
	cs.linkHuman = true
	alias := filepath.Join(home, "settings")
	if err := os.Symlink(filepath.Join(home, ".ssh"), alias); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(alias, "example")
	res, verr := d.verbFileStat(cs, mustJSON(map[string]any{"path": path}))
	if verr != nil {
		t.Fatal(verr)
	}
	real := filepath.Join(home, ".ssh", "example")
	if got := res.(map[string]any)["protected"]; got != real {
		t.Fatalf("question shows %v, want %s", got, real)
	}
	j := newJob("ab", Endpoint{Path: "/example"}, Endpoint{Host: "v", Path: path}, transferOptions{Human: true})
	d.transfers.jobs[j.id] = j
	j.answerAll = "replace"
	j.answers["example"] = "replace"
	count := 0
	d.transfers.changed = func(row TransferRow) {
		if row.State != transferConflict {
			return
		}
		count++
		if len(row.Conflicts) != 1 || row.Conflicts[0].Path != real {
			t.Fatalf("unexpected question: %+v", row.Conflicts)
		}
		for _, c := range []*connState{{paneOnly: true}, {peerUnread: true}, {viaLink: true}} {
			for _, choice := range []string{"replace", "skip", "keep-both"} {
				if _, err := d.verbTransferAnswer(c, mustJSON(map[string]any{"id": j.id, "choice": choice, "rel": "example"})); err == nil {
					t.Fatal("accepted an answer from a program")
				}
			}
		}
		if err := j.answer([]string{"other"}, "replace", false, true); err == nil {
			t.Fatal("accepted an answer for a different file")
		}
		choice := "replace"
		if count == 2 {
			choice = "skip"
		}
		if err := j.answer([]string{"example"}, choice, false, true); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []string{"replace", "skip"} {
		got, err := d.transfers.ask(t.Context(), j, []ConflictItem{{Rel: "example", Path: real, Protected: true}})
		if err != nil || count != i+1 || got["example"] != want {
			t.Fatalf("attempt %d: %d questions, %v, %v", i+1, count, got, err)
		}
	}
}

func TestAnswerReplacesOnlyForItsCaller(t *testing.T) {
	for _, tc := range []struct {
		person, answers, want bool
	}{{true, true, true}, {true, false, false}, {false, false, true}, {false, true, true}} {
		j := newJob("ab", Endpoint{Path: "/a"}, Endpoint{Host: "v", Path: "/b"}, transferOptions{Human: tc.person})
		j.pending = []ConflictItem{{Rel: "a"}}
		if got := j.answer([]string{"a"}, "replace", false, tc.answers) == nil; got != tc.want {
			t.Errorf("a copy of the person %v, answered by the person %v: accepted %v", tc.person, tc.answers, got)
		}
	}
}
