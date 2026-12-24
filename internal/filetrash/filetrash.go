// Package filetrash puts files in the freedesktop.org home trash and takes
// them out again. The client's Files view and the daemon's file-trash verb
// use it, so a file trashed on another machine goes where that machine's
// desktop trash shows it.
package filetrash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
	"github.com/adrg/xdg"
)

// DirFunc resolves the home trash directory. It is a variable so a test can
// point it at a temporary tree, which is the only way to exercise the real
// rename without putting anything in the user's own trash.
var DirFunc = homeTrashDir

func homeTrashDir() (string, error) {
	if !Available() {
		return "", ErrNoTrash
	}
	if xdg.DataHome == "" {
		return "", errors.New("no data directory")
	}
	return filepath.Join(xdg.DataHome, "Trash"), nil
}

// ErrNoTrash is the error of a system with no trash tuios can use.
var ErrNoTrash = errors.New("no trash on this system")

// Available reports whether this system has a trash tuios can put a file
// in. Windows does not, and a delete there is permanent and says so.
func Available() bool { return runtime.GOOS != "windows" }

// Open opens the folder that holds path and calls do with it and the name of
// path in it. A caller that must not follow a link to another place passes one
// to PutUndoable and Restore, which then move the file between open folders.
// With a nil Open they move it by its path.
type Open func(path string, do func(dir *os.Root, name string) error) error

func (open Open) lstat(path string) error {
	if open == nil {
		_, err := os.Lstat(path)
		return err
	}
	return open(path, func(dir *os.Root, name string) error {
		_, err := dir.Lstat(name)
		return err
	})
}

func (open Open) put(path, filesDir, name string) error {
	if open == nil {
		return os.Rename(path, filepath.Join(filesDir, name))
	}
	return open.withTrash(path, filesDir, func(dir *os.Root, base string, trash *os.Root) error {
		return pathroot.RenameAcross(dir, base, trash, name)
	})
}

func (open Open) restore(filesDir, name, path string) error {
	if open == nil {
		return os.Rename(filepath.Join(filesDir, name), path)
	}
	return open.withTrash(path, filesDir, func(dir *os.Root, base string, trash *os.Root) error {
		return pathroot.RenameAcross(trash, name, dir, base)
	})
}

func (open Open) withTrash(path, filesDir string, do func(dir *os.Root, base string, trash *os.Root) error) error {
	trash, err := os.OpenRoot(filesDir)
	if err != nil {
		return err
	}
	defer func() { _ = trash.Close() }()
	return open(path, func(dir *os.Root, base string) error { return do(dir, base, trash) })
}

// Put moves every path to the trash and reports how many went.
//
// A partial failure keeps going and reports the first error. One file in a set
// that is on another disk, or in a folder the user cannot write to, must not
// cost the rest of the set.
func Put(paths []string, now time.Time) (int, error) {
	dir, err := DirFunc()
	if err != nil {
		return 0, err
	}
	files := filepath.Join(dir, "files")
	info := filepath.Join(dir, "info")
	if err := os.MkdirAll(files, 0o700); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(info, 0o700); err != nil {
		return 0, err
	}

	ok := 0
	var firstErr error
	for _, p := range paths {
		if _, err := trashOne(nil, files, info, p, now); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		ok++
	}
	return ok, firstErr
}

// Item is one path the trash took: where it was, and where it is in the
// trash, for an undo.
type Item struct {
	From string `json:"from"`
	File string `json:"file"`
	Info string `json:"info"`
}

// PutUndoable is Put that answers where each path went.
func PutUndoable(paths []string, now time.Time, open Open) ([]Item, error) {
	dir, err := DirFunc()
	if err != nil {
		return nil, err
	}
	files := filepath.Join(dir, "files")
	info := filepath.Join(dir, "info")
	if err := os.MkdirAll(files, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(info, 0o700); err != nil {
		return nil, err
	}
	var out []Item
	var firstErr error
	for _, p := range paths {
		name, err := trashOne(open, files, info, p, now)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		abs, _ := filepath.Abs(p)
		out = append(out, Item{From: abs, File: filepath.Join(files, name), Info: filepath.Join(info, name+".trashinfo")})
	}
	return out, firstErr
}

func trashOne(open Open, filesDir, infoDir, path string, now time.Time) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if err := open.lstat(abs); err != nil {
		return "", err
	}
	base := filepath.Base(abs)
	if base == "" || base == "." || base == string(os.PathSeparator) {
		return "", errfmt.Errorf("cannot trash %s", path)
	}

	name, infoFile, err := claimTrashName(infoDir, base)
	if err != nil {
		return "", err
	}
	body := "[Trash Info]\nPath=" + trashInfoPath(abs) +
		"\nDeletionDate=" + now.Format("2006-01-02T15:04:05") + "\n"
	if _, err := infoFile.WriteString(body); err != nil {
		_ = infoFile.Close()
		_ = os.Remove(filepath.Join(infoDir, name+".trashinfo"))
		return "", err
	}
	if err := infoFile.Close(); err != nil {
		_ = os.Remove(filepath.Join(infoDir, name+".trashinfo"))
		return "", err
	}

	if err := open.put(abs, filesDir, name); err != nil {
		_ = os.Remove(filepath.Join(infoDir, name+".trashinfo"))
		return "", err
	}
	return name, nil
}

func claimTrashName(infoDir, base string) (string, *os.File, error) {
	ext := filepath.Ext(base)
	stem := base[:len(base)-len(ext)]
	for i := range 1000 {
		name := base
		if i > 0 {
			name = fmt.Sprintf("%s.%d%s", stem, i, ext)
		}
		f, err := os.OpenFile(filepath.Join(infoDir, name+".trashinfo"),
			os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			return name, f, nil
		}
		if !os.IsExist(err) {
			return "", nil, err
		}
	}
	return "", nil, errfmt.Errorf("%s: the trash already holds 1000 of these", base)
}

func trashInfoPath(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			b.WriteByte(c)
		case c == '-' || c == '_' || c == '.' || c == '~' || c == '/':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// Restore puts the file a Put took back where it was. file is the path in
// the trash, and to the path it came from: the trash's info file must name
// it, so a call cannot move any other file of the trash, or put one
// somewhere else. A path that is there now is left as it is.
func Restore(file, to string, open Open) error {
	dir, err := DirFunc()
	if err != nil {
		return err
	}
	files := filepath.Join(dir, "files")
	name := filepath.Base(file)
	if filepath.Clean(file) != filepath.Join(files, name) || name == "." || name == string(os.PathSeparator) {
		return errfmt.Errorf("%s is not in the trash", file)
	}
	info := filepath.Join(dir, "info", name+".trashinfo")
	body, err := os.ReadFile(info)
	if err != nil {
		return errfmt.Errorf("the trash has no record of %s", name)
	}
	if !strings.Contains(string(body), "\nPath="+trashInfoPath(filepath.Clean(to))+"\n") {
		return errfmt.Errorf("the trash has %s from another place", name)
	}
	if err := open.lstat(to); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := open.restore(files, name, to); err != nil {
		return err
	}
	_ = os.Remove(info)
	return nil
}
