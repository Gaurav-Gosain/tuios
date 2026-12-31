package tuie2e

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestEachCallerReplacesAnOrdinaryFileAndNoProtectedOne copies a new build
// over an old one with --conflict replace, for a person at a shell, a program
// in a pane and a call over a link. The old file must hold the new bytes, and
// no second file may appear beside it. A replace that ends as a keep-both
// with no word is the fault this test guards against.
//
// Each caller then writes and reads files that build protects: a private
// key, a file in ~/.ssh, a shell start file and the tuios config. No caller
// here answers a question, so each copy must be refused with a reason, and
// build's files must stay as they are.
//
// The receive folder is not there at the start. A copy to a file in it must
// make it, with no --mkdir.
func TestEachCallerReplacesAnOrdinaryFileAndNoProtectedOne(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	home := farHome(remote)
	writeRemoteConfig(t, remote, relayFilesPolicy)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))
	pane, cwd := copyTestPane(t, base, "work")
	config := filepath.Join(xdgDir(remote, "XDG_CONFIG_HOME"), "tuios", "config.toml")
	protected := map[string]string{
		filepath.Join(home, ".ssh", "id_ed25519"): "the private key\n",
		filepath.Join(home, ".bashrc"):            "# the person's own\n",
		config:                                    relayFilesPolicy,
	}
	for path, body := range protected {
		writeFarFile(t, path, body, 0o600)
	}
	fresh := filepath.Join(home, ".ssh", "authorized_keys")
	old := filepath.Join(home, "dev", "app.bin")
	src := filepath.Join(cwd, "app.bin")
	record := map[string]any{}
	defer func() { saveTransferArtifact(t, "cp-callers", record) }()

	callers := map[string]func(from, to string) (bool, string){
		"a person at a shell": func(from, to string) (bool, string) {
			r := runTuios(t, base, "cp", "--conflict", "replace", from, to)
			return r.Code == 0, r.Stdout + r.Stderr
		},
		"a program in a pane": func(from, to string) (bool, string) {
			done := filepath.Join(t.TempDir(), "code")
			typeInPane(t, base, "work", pane, "clear; "+tuiosBin+" cp --quiet --conflict replace '"+from+"' '"+to+"'; echo $? >"+done)
			code := waitPaneExit(t, base, "work", pane, done, 30*time.Second)
			return code == 0, paneScreen(t, base, "work", pane)
		},
	}
	for who, cp := range callers {
		writeFarFile(t, old, "the old build\n", 0o644)
		writeFarFile(t, src, "the new build of "+who+"\n", 0o644)
		ok, out := cp(src, "build:~/dev/app.bin")
		record[who+" replaces"] = out
		got, _ := os.ReadFile(old)
		names, _ := os.ReadDir(filepath.Dir(old))
		if !ok || string(got) != "the new build of "+who+"\n" || len(names) != 1 {
			t.Errorf("ASSERTION: %s asked for a replace: ok %v, the file holds %q, the folder holds %v\n%s", who, ok, got, names, out)
		}

		if err := os.RemoveAll(filepath.Join(home, "Downloads")); err != nil {
			t.Fatal(err)
		}
		for _, to := range []string{"~/Downloads/tuios/app.bin", "~/Downloads/tuios/"} {
			ok, out = cp(src, "build:"+to)
			got, _ = os.ReadFile(filepath.Join(home, "Downloads", "tuios", "app.bin"))
			if !ok || string(got) != "the new build of "+who+"\n" {
				t.Errorf("ASSERTION: %s could not copy to %s on a machine without that folder: %q\n%s", who, to, got, out)
			}
			if err := os.RemoveAll(filepath.Join(home, "Downloads")); err != nil {
				t.Fatal(err)
			}
		}

		for path, body := range protected {
			ok, out := cp(src, "build:"+path)
			record[who+" writes "+path] = out
			if ok {
				t.Errorf("ASSERTION: %s wrote %s\n%s", who, path, out)
			}
			if got, _ := os.ReadFile(path); string(got) != body {
				t.Errorf("ASSERTION: %s changed %s to %q", who, path, got)
			}
		}
		if ok, out := cp(src, "build:"+fresh); ok {
			t.Errorf("ASSERTION: %s wrote %s\n%s", who, fresh, out)
		}
		if names, _ := os.ReadDir(filepath.Dir(fresh)); len(names) != 1 {
			t.Errorf("ASSERTION: %s left another file beside the key: %v", who, names)
		}
		stolen := filepath.Join(cwd, "stolen")
		if ok, out := cp("build:~/.ssh/id_ed25519", stolen); ok {
			t.Errorf("ASSERTION: %s read a private key\n%s", who, out)
		}
		if _, err := os.Stat(stolen); err == nil {
			t.Errorf("ASSERTION: %s has a copy of the private key", who)
		}
	}

	writeFarFile(t, old, "the old build\n", 0o644)
	writeFarFile(t, src, "an answer\n", 0o644)
	done := filepath.Join(t.TempDir(), "code")
	typeInPane(t, base, "work", pane, "clear; "+tuiosBin+" cp app.bin build:dev/; echo $? >"+done)
	waitPaneScreen(t, base, "work", pane, 30*time.Second, "Replace it, keep both, or skip?")
	pressInPane(t, base, "work", pane, "r")
	if c := waitPaneExit(t, base, "work", pane, done, 30*time.Second); c != 0 {
		t.Errorf("ASSERTION: a replace answered in a pane exited %d\n%s", c, paneScreen(t, base, "work", pane))
	}
	if got, _ := os.ReadFile(old); string(got) != "an answer\n" {
		t.Errorf("ASSERTION: a replace answered in a pane left %q", got)
	}

	far := dialHostVerbs(t, base)
	writeFarFile(t, filepath.Join(home, "new.bin"), "from the link\n", 0o644)
	var row transferRow
	far.must("transfer-start", map[string]any{
		"src": map[string]any{"path": "~/new.bin"}, "dst": map[string]any{"path": "~/dev/app.bin"}, "conflict": "replace",
	}, &row)
	row = farTransfer(t, far, row.ID, 30*time.Second)
	got, _ := os.ReadFile(old)
	if names, _ := os.ReadDir(filepath.Dir(old)); row.State != "done" || string(got) != "from the link\n" || len(names) != 1 {
		t.Errorf("ASSERTION: a call over a link asked for a replace: %s, the file holds %q, the folder holds %v", row.State, got, names)
	}
	for path, body := range protected {
		_, err := far.call("transfer-start", map[string]any{
			"src": map[string]any{"path": "~/new.bin"}, "dst": map[string]any{"path": path}, "conflict": "replace",
		})
		record["a link writes "+path] = errString(err)
		if got, _ := os.ReadFile(path); !forbidden(err) || string(got) != body {
			t.Errorf("ASSERTION: a call over a link to %s was not refused: %v, it holds %q", path, err, got)
		}
	}
	if _, err := far.call("transfer-start", map[string]any{
		"src": map[string]any{"path": "~/.ssh/id_ed25519"}, "dst": map[string]any{"path": "~/dev/key"},
	}); !forbidden(err) {
		t.Errorf("ASSERTION: a call over a link read a private key: %v", err)
	}
}
