package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/fileops"
	"github.com/Gaurav-Gosain/tuios/internal/filetrash"
)

var fileActionArgs = map[string]string{
	"file_create":         "a folder and a name, such as ~/notes todo.md. A name that ends in / makes a folder",
	"file_rename":         "a path and its new name",
	"file_delete":         "one or more paths",
	"file_delete_forever": "one or more paths",
	"file_copy":           "one or more paths",
	"file_cut":            "one or more paths",
	"file_paste":          "the folder to paste into",
	"file_edit":           "the file to edit",
}

// IsFileAction reports whether name is a files section action that the
// daemon runs on the paths given after it, as in run-command file_rename PATH
// NAME. The TUI runs the same actions on the row under its cursor; both go
// through package fileops.
func IsFileAction(name string) bool {
	_, ok := fileActionArgs[name]
	return ok
}

func (d *Daemon) runFileAction(sess *Session, name string, args []string, base NewWindowOptions, onExit func(ptyID string)) (map[string]any, error) {
	if c := base.caller; c != nil && c.viaLink {
		return nil, newVerbError(ErrVerbForbidden, name+" is refused for a linked machine. Use the file verbs, such as file-rename, which check what the link may change")
	}
	named := name == "file_create" || name == "file_rename"
	want := 1
	if named {
		want = 2
	}
	single := named || name == "file_paste" || name == "file_edit"
	if len(args) < want || single && len(args) != want {
		return nil, invalidParam("args", name+" takes "+fileActionArgs[name])
	}
	pathArgs := args
	if named {
		pathArgs = args[:1]
	}
	paths := make([]string, 0, len(pathArgs))
	for _, raw := range pathArgs {
		p, verr := expandPath(raw)
		if verr != nil {
			return nil, verr
		}
		paths = append(paths, p)
	}
	switch name {
	case "file_create":
		return headlessFileCreate(paths[0], args[1])
	case "file_rename":
		return headlessFileRename(paths[0], args[1])
	case "file_delete":
		if v, _, _ := d.optionsFor(base.caller, sess).lookup("appearance.sidebar.file_delete"); v == config.SidebarFileDeletePermanent {
			return headlessFileDeleteForever(paths)
		}
		return headlessFileTrash(paths)
	case "file_delete_forever":
		return headlessFileDeleteForever(paths)
	case "file_copy", "file_cut":
		return headlessFileClip(sess, paths, name == "file_cut")
	case "file_paste":
		return headlessFilePaste(sess, paths[0])
	default:
		return d.headlessFileEdit(sess, paths[0], base, onExit)
	}
}

func fileRefused(err error) error { return actionRefused("%s", fileops.Explain(err)) }

func headlessFileCreate(dir, name string) (map[string]any, error) {
	said, err := fileops.Create(dir, name)
	if err != nil {
		return nil, fileRefused(err)
	}
	clean, _ := fileops.RelativeUnder(fileops.TrimTrailingSeparators(strings.TrimSpace(name)))
	return map[string]any{"path": filepath.Join(dir, clean), "said": said}, nil
}

func headlessFileRename(path, name string) (map[string]any, error) {
	dir := filepath.Dir(path)
	said, err := fileops.Rename(dir, filepath.Base(path), name)
	if err != nil {
		return nil, fileRefused(err)
	}
	clean, _ := fileops.RelativeUnder(strings.TrimSpace(name))
	return map[string]any{"from": path, "to": filepath.Join(dir, clean), "said": said}, nil
}

func refuseRootPaths(paths []string) error {
	home, _ := os.UserHomeDir()
	for _, p := range paths {
		if p == "/" || p == home {
			return actionRefused("tuios does not delete %s", p)
		}
	}
	return nil
}

func headlessFileTrash(paths []string) (map[string]any, error) {
	if err := refuseRootPaths(paths); err != nil {
		return nil, err
	}
	if !filetrash.Available() {
		return nil, actionRefused("This system has no trash. Use file_delete_forever to delete for good.")
	}
	n, err := fileops.Trash(paths, time.Now())
	if err != nil && n == 0 {
		return nil, actionRefused("%s", fileops.ExplainTrash(err))
	}
	out := map[string]any{"trashed": n}
	if err != nil {
		out["error"] = fileops.ExplainTrash(err)
	}
	return out, nil
}

func headlessFileDeleteForever(paths []string) (map[string]any, error) {
	if err := refuseRootPaths(paths); err != nil {
		return nil, err
	}
	n, err := fileops.Delete(paths)
	if err != nil && n == 0 {
		return nil, fileRefused(err)
	}
	out := map[string]any{"deleted": n}
	if err != nil {
		out["error"] = fileops.Explain(err)
	}
	return out, nil
}

func headlessFileClip(sess *Session, paths []string, move bool) (map[string]any, error) {
	for _, p := range paths {
		if _, err := os.Lstat(p); err != nil {
			return nil, fileRefused(err)
		}
	}
	sess.fileClipMu.Lock()
	sess.fileClip = fileops.Clipboard{Paths: paths, Move: move}
	sess.fileClipMu.Unlock()
	return map[string]any{"paths": paths, "move": move}, nil
}

func headlessFilePaste(sess *Session, dir string) (map[string]any, error) {
	sess.fileClipMu.Lock()
	clip := sess.fileClip
	if clip.Move {
		sess.fileClip = fileops.Clipboard{}
	}
	sess.fileClipMu.Unlock()
	if clip.Empty() {
		return nil, actionRefused("Copy or cut a file first.")
	}
	done, renamed, err := fileops.Paste(dir, clip)
	if err != nil && done == 0 {
		return nil, fileRefused(err)
	}
	out := map[string]any{"dir": dir, "done": done, "renamed": renamed, "move": clip.Move}
	if err != nil {
		out["error"] = fileops.Explain(err)
	}
	return out, nil
}

func (d *Daemon) headlessFileEdit(sess *Session, path string, base NewWindowOptions, onExit func(ptyID string)) (map[string]any, error) {
	isDir, note, err := fileops.CheckEditable(path)
	if note != "" {
		if err != nil {
			LogBasic("file_edit %s: %v", path, err)
		}
		return nil, actionRefused("%s", note)
	}
	if isDir {
		return nil, actionRefused("That is a folder. tuios edits only files.")
	}
	editor, _, _ := d.optionsFor(base.caller, sess).lookup("appearance.sidebar.editor")
	argv, err := fileops.EditorArgv(editor)
	if err != nil {
		return nil, actionRefused("tuios can not read the editor command. Change appearance.sidebar.editor.")
	}
	if _, err := exec.LookPath(argv[0]); err != nil {
		return nil, actionRefused("tuios could not find the editor %s. Set appearance.sidebar.editor.", argv[0])
	}
	opts := base
	opts.Command = fileops.EditorCommand(argv, path, 0)
	opts.Cwd = filepath.Dir(path)
	opts.Name = filepath.Base(path)
	opts.Focus = true
	win, err := d.startWindow(d.openerOf(opts.caller), sess, opts, onExit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"window_id": win.ID, "editor": argv[0]}, nil
}
