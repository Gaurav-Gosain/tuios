package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (r *hpRig) callArgs(action string, args ...string) (map[string]any, string, error) {
	r.t.Helper()
	params, _ := json.Marshal(map[string]any{"session": r.sess, "command": action, "args": args})
	out, err := tuiosCLI(r.t, r.base, "call", "run-command", string(params))
	r.note(fmt.Sprintf("call run-command %s %q: err %v %s", action, args, err, strings.TrimSpace(out)))
	if strings.Contains(out, "requires an attached client") || strings.Contains(out, "needs an attached client") {
		r.t.Fatalf("%s still needs a client:\n%s", action, out)
	}
	var res map[string]any
	if err == nil {
		_ = json.Unmarshal([]byte(out), &res)
	}
	return res, out, err
}

func (r *hpRig) fileOK(action string, args ...string) map[string]any {
	r.t.Helper()
	res, out, err := r.callArgs(action, args...)
	if err != nil {
		r.t.Fatalf("%s %q: %v\n%s", action, args, err, out)
	}
	return res
}

func (r *hpRig) fileRefused(want, action string, args ...string) {
	r.t.Helper()
	_, out, err := r.callArgs(action, args...)
	if err == nil {
		r.t.Fatalf("%s %q succeeded, want a refusal that says %q:\n%s", action, args, want, out)
	}
	if !strings.Contains(out, want) {
		r.t.Fatalf("%s %q refused with %q, want it to say %q", action, args, strings.TrimSpace(out), want)
	}
}

func requireFile(t *testing.T, path string, dir bool, what string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("%s: %s is not there: %v", what, path, err)
	}
	if info.IsDir() != dir {
		t.Fatalf("%s: %s is a folder: %v, want %v", what, path, info.IsDir(), dir)
	}
}

func requireGone(t *testing.T, path, what string) {
	t.Helper()
	if _, err := os.Lstat(path); err == nil {
		t.Fatalf("%s: %s is still there", what, path)
	}
}

// TestHeadlessFileActions: with no TUI client on a session, run-command runs
// the files section's actions on the paths given after the action name:
// file_create, file_rename, file_copy, file_cut, file_paste, file_delete,
// file_delete_forever and file_edit. The TUI runs the same actions on the row
// under its cursor, through the same package. Every step but one goes through
// the run-command JSON verb; the rename goes through the tuios run-command
// CLI. Each step is checked on disk. The transcript goes to
// headless-files.txt.
//
// How this could pass wrongly, written down first:
//   - An answer could say the work was done when it was not. Every step is
//     read back from the disk, not from the answer.
//   - A paste could overwrite a name that is in use. The second paste of the
//     same file must land under a new name, and the first copy must keep its
//     content.
//   - A cut could copy. The source must be gone after the paste, and a second
//     paste must refuse, since a cut is pasted once.
//   - file_delete could delete for good. The file must arrive in the trash
//     under the test's own data folder, and file_delete_forever must not put
//     it there.
//   - A refusal could still change the disk. A name that goes up out of the
//     folder must make nothing outside it.
//   - file_edit could open a shell. A fake editor records the argv it ran
//     with, which must name the file.
func TestHeadlessFileActions(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	r := &hpRig{t: t, base: base, sess: "headless-files"}
	defer r.save("headless-files.txt")
	if out, err := tuiosCLI(t, base, "new", r.sess, "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	dir := filepath.Join(base, "work")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(dir, "notes")

	if res := r.fileOK("file_create", dir, "notes/"); res["path"] != notes {
		t.Fatalf("file_create notes/ answered path %v, want %s", res["path"], notes)
	}
	requireFile(t, notes, true, "file_create notes/")
	r.fileOK("file_create", dir, "a.txt")
	requireFile(t, filepath.Join(dir, "a.txt"), false, "file_create a.txt")
	r.fileRefused("That name is already in use.", "file_create", dir, "a.txt")
	r.fileRefused("That name goes outside this folder.", "file_create", dir, "../escape.txt")
	requireGone(t, filepath.Join(base, "escape.txt"), "file_create ../escape.txt")

	r.must("file_rename", filepath.Join(dir, "a.txt"), "b.txt")
	b := filepath.Join(dir, "b.txt")
	requireGone(t, filepath.Join(dir, "a.txt"), "file_rename")
	requireFile(t, b, false, "file_rename")
	if err := os.WriteFile(b, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}

	r.fileOK("file_copy", b)
	if res := r.fileOK("file_paste", notes); fmt.Sprint(res["done"]) != "1" || fmt.Sprint(res["renamed"]) != "0" {
		t.Fatalf("the first paste answered %v, want done 1 renamed 0", res)
	}
	requireFile(t, filepath.Join(notes, "b.txt"), false, "file_paste")
	requireFile(t, b, false, "file_paste of a copy keeps the source")
	if err := os.WriteFile(b, []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := r.fileOK("file_paste", notes); fmt.Sprint(res["renamed"]) != "1" {
		t.Fatalf("the second paste answered %v, want renamed 1", res)
	}
	if data, _ := os.ReadFile(filepath.Join(notes, "b.txt")); string(data) != "first" {
		t.Fatalf("the second paste overwrote notes/b.txt: it holds %q", data)
	}
	requireFile(t, filepath.Join(notes, "b (1).txt"), false, "the second paste")

	r.fileOK("file_cut", b)
	r.fileOK("file_paste", notes)
	requireGone(t, b, "file_paste of a cut")
	requireFile(t, filepath.Join(notes, "b (2).txt"), false, "file_paste of a cut")
	r.fileRefused("Copy or cut a file first.", "file_paste", notes)

	gone := filepath.Join(notes, "b (2).txt")
	if res := r.fileOK("file_delete", gone); fmt.Sprint(res["trashed"]) != "1" {
		t.Fatalf("file_delete answered %v, want trashed 1", res)
	}
	requireGone(t, gone, "file_delete")
	trash := filepath.Join(xdgDir(base, "XDG_DATA_HOME"), "Trash", "files")
	requireFile(t, filepath.Join(trash, "b (2).txt"), false, "file_delete puts the file in the trash")
	forever := filepath.Join(notes, "b (1).txt")
	r.fileOK("file_delete_forever", forever)
	requireGone(t, forever, "file_delete_forever")
	requireGone(t, filepath.Join(trash, "b (1).txt"), "file_delete_forever does not use the trash")

	record := filepath.Join(base, "editor.argv")
	editor := filepath.Join(base, "fake-editor")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + record + "\n"
	if err := os.WriteFile(editor, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	params, _ := json.Marshal(map[string]any{"session": r.sess, "key": "appearance.sidebar.editor", "value": editor})
	if out, err := tuiosCLI(t, base, "call", "set-option", string(params)); err != nil {
		t.Fatalf("set-option appearance.sidebar.editor: %v\n%s", err, out)
	}
	edited := filepath.Join(notes, "b.txt")
	if res := r.fileOK("file_edit", edited); res["window_id"] == nil {
		t.Fatalf("file_edit answered %v, want a window_id", res)
	}
	deadline := time.Now().Add(uiTimeout)
	for {
		data, err := os.ReadFile(record)
		if err == nil && strings.TrimSpace(string(data)) == edited {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the editor did not run on %s: argv %q, err %v", edited, data, err)
		}
		pause(t, "poll again", 100*time.Millisecond)
	}
	r.fileRefused("That is a folder", "file_edit", notes)

	r.fileRefused("takes a path and its new name", "file_rename", edited)
	r.fileRefused("give an absolute path", "file_delete", "relative.txt")
	r.fileRefused("tuios does not delete", "file_delete_forever", "~")
}
