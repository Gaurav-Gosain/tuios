// Package fileops holds the file operations of the files section: make, rename,
// delete, copy and move a file, and open one in an editor. The TUI's files
// sidebar and the daemon's headless file actions both call it, so a file action
// does the same thing whichever client asks for it.
package fileops

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

func Create(cwd, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty path")
	}
	isDir := strings.HasSuffix(raw, "/") || strings.HasSuffix(raw, string(os.PathSeparator))
	clean, err := RelativeUnder(strings.TrimRightFunc(raw, isPathSeparator))
	if err != nil {
		return "", err
	}
	full := filepath.Join(cwd, clean)
	if _, err := os.Lstat(full); err == nil {
		return "", errfmt.Errorf("already exists: %s", clean)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if isDir {
		if err := os.MkdirAll(full, 0o755); err != nil { //nolint:gosec // the user asked for this file or folder, so it gets ordinary permissions less the umask
			return "", err
		}
		return "New folder " + clean, nil
	}
	if parent := filepath.Dir(full); parent != cwd {
		if err := os.MkdirAll(parent, 0o755); err != nil { //nolint:gosec // the user asked for this file or folder, so it gets ordinary permissions less the umask
			return "", err
		}
	}
	f, err := os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644) //nolint:gosec // the user asked for this file or folder, so it gets ordinary permissions less the umask
	if err != nil {
		return "", err
	}
	_ = f.Close()
	return "New file " + clean, nil
}

// Rename renames oldName to newName in the folder cwd and never replaces an
// entry at newName, even one that appears after the check. Linux uses
// renameat2 with RENAME_NOREPLACE, macOS renamex_np with RENAME_EXCL, Windows
// MoveFileEx without MOVEFILE_REPLACE_EXISTING, and other systems a hard link
// and a remove. A folder can not be hard linked and some filesystems have no
// hard links, so there the fallback is a check and a rename, which a name that
// appears in between can still beat. The technique follows spf13/fileflow.
func Rename(cwd, oldName, newName string) (string, error) {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return "", errors.New("new name is empty")
	}
	if newName == oldName {
		return "", errors.New("name unchanged")
	}
	clean, err := RelativeUnder(newName)
	if err != nil {
		return "", err
	}
	src := filepath.Join(cwd, oldName)
	dst := filepath.Join(cwd, clean)
	if _, err := os.Lstat(src); err != nil {
		return "", err
	}
	if _, err := os.Lstat(dst); err == nil {
		return "", errfmt.Errorf("destination already exists: %s", clean)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if parent := filepath.Dir(dst); parent != cwd {
		if err := os.MkdirAll(parent, 0o755); err != nil { //nolint:gosec // the user asked for this file or folder, so it gets ordinary permissions less the umask
			return "", err
		}
	}
	if beforePublish != nil {
		beforePublish(dst)
	}
	if err := renameNoReplace(src, dst); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", errfmt.Errorf("destination already exists: %s", clean)
		}
		return "", err
	}
	return "Renamed " + oldName + " to " + clean, nil
}

func RelativeUnder(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("empty path")
	}
	if filepath.IsAbs(raw) {
		return "", errors.New("absolute paths not allowed")
	}
	clean := filepath.Clean(raw)
	if clean == "." {
		return "", errors.New("empty path")
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", errors.New("path escapes the current directory")
	}
	return clean, nil
}

func Delete(paths []string) (int, error) {
	ok := 0
	var firstErr error
	for _, p := range paths {
		if err := os.RemoveAll(p); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		ok++
	}
	return ok, firstErr
}

// CopyTree copies src to dst and never replaces an entry at dst. A regular
// file goes to a temporary file in the destination folder first, and takes
// its name only when its data is on disk, so a failed copy leaves no partial
// file. When the copy fails, CopyTree removes what it made. The data copy is
// io.Copy, so Linux still uses copy_file_range.
func CopyTree(src, dst string) error {
	err := copyTree(src, dst)
	if errors.Is(err, errDstTaken) {
		return &os.PathError{Op: "copy", Path: dst, Err: fs.ErrExist}
	}
	return err
}

var errDstTaken = errors.New("destination taken")

var beforePublish func(dst string)

var copyContents = func(dst, src *os.File) error {
	_, err := io.Copy(dst, src)
	return err
}

func copyTree(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return taken(os.Symlink(target, dst))
	case info.IsDir():
		if err := os.Mkdir(dst, info.Mode().Perm()); err != nil {
			return taken(err)
		}
		if err := copyChildren(src, dst); err != nil {
			_ = os.RemoveAll(dst)
			return err
		}
		return nil
	case info.Mode().IsRegular():
		return copyFile(src, dst, info)
	default:
		return errfmt.Errorf("cannot copy special file: %s", src)
	}
}

func copyChildren(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := CopyTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string, info fs.FileInfo) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tuios-copy-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if err = copyContents(tmp, in); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	_ = os.Chtimes(tmpName, time.Time{}, info.ModTime())
	if beforePublish != nil {
		beforePublish(dst)
	}
	return taken(renameNoReplace(tmpName, dst))
}

func taken(err error) error {
	if errors.Is(err, fs.ErrExist) {
		return errDstTaken
	}
	return err
}

type Clipboard struct {
	Paths []string
	Move  bool
}

func (c Clipboard) Empty() bool { return len(c.Paths) == 0 }

func Paste(cwd string, clip Clipboard) (done, renamed int, err error) {
	if clip.Empty() {
		return 0, 0, errors.New("clipboard is empty")
	}
	var firstErr error
	for _, src := range clip.Paths {
		if _, perr := PasteOne(cwd, src, clip.Move, &renamed); perr != nil {
			if firstErr == nil {
				firstErr = perr
			}
			continue
		}
		done++
	}
	return done, renamed, firstErr
}

// PasteOne copies or moves src into the folder cwd under a free name, and
// counts a renamed copy in renamed. It answers where the copy landed. When a
// name is taken between the check and the rename, it tries the next free
// name, so it never replaces a file.
func PasteOne(cwd, src string, move bool, renamed *int) (string, error) {
	if withinTree(src, cwd) {
		return "", errfmt.Errorf("%s: cannot paste a folder into itself", filepath.Base(src))
	}
	base := filepath.Join(cwd, filepath.Base(src))
	crossDevice := false
	for i := range maxRenames {
		dst := numbered(base, i)
		if _, err := os.Lstat(dst); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return "", err
		}
		err := pasteTo(src, dst, move, &crossDevice)
		if errors.Is(err, errDstTaken) {
			continue
		}
		if err != nil {
			return "", err
		}
		if i > 0 {
			*renamed++
		}
		return dst, nil
	}
	return "", errfmt.Errorf("%s: %d renames exhausted", base, maxRenames)
}

const maxRenames = 1000

// RenameNoReplace renames src to dst and never replaces an entry at dst. When
// dst exists, the error matches fs.ErrExist.
func RenameNoReplace(src, dst string) error { return renameNoReplace(src, dst) }

// MoveNoReplace moves src to dst and never replaces an entry at dst. When dst
// exists, the error matches fs.ErrExist. Across disks it copies the whole tree
// and removes src only after the copy is complete.
func MoveNoReplace(src, dst string) error {
	crossDevice := false
	err := pasteTo(src, dst, true, &crossDevice)
	if errors.Is(err, errDstTaken) {
		return &os.LinkError{Op: "rename", Old: src, New: dst, Err: fs.ErrExist}
	}
	return err
}

func pasteTo(src, dst string, move bool, crossDevice *bool) error {
	if !move {
		return copyTree(src, dst)
	}
	if !*crossDevice {
		if beforePublish != nil {
			beforePublish(dst)
		}
		err := renameNoReplace(src, dst)
		if !isCrossDevice(err) {
			return taken(err)
		}
		*crossDevice = true
	}
	if err := copyTree(src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

func withinTree(src, dir string) bool {
	src = filepath.Clean(src)
	dir = filepath.Clean(dir)
	if src == dir {
		return true
	}
	return strings.HasPrefix(dir, src+string(os.PathSeparator))
}

func numbered(base string, i int) string {
	if i == 0 {
		return base
	}
	ext := filepath.Ext(base)
	return fmt.Sprintf("%s (%d)%s", base[:len(base)-len(ext)], i, ext)
}

func checkThenRename(src, dst string) error {
	if _, err := os.Lstat(dst); err == nil {
		return &os.LinkError{Op: "rename", Old: src, New: dst, Err: fs.ErrExist}
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(src, dst)
}

func Explain(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "That file is gone. The list is out of date."
	case errors.Is(err, fs.ErrPermission):
		return "You can not write to that folder."
	case errors.Is(err, syscall.EROFS):
		return "That disk is read only."
	case errors.Is(err, syscall.ENOSPC):
		return "That disk is full."
	case errors.Is(err, syscall.EXDEV):
		return "That file is on another disk. Use permanent delete."
	case errors.Is(err, fs.ErrExist):
		return "That name is already in use."
	}
	msg := err.Error()
	if strings.HasPrefix(msg, "already exists: ") {
		return "That name is already in use."
	}
	if strings.HasPrefix(msg, "destination already exists: ") {
		return "That name is already in use."
	}
	switch msg {
	case "empty path", "new name is empty":
		return "Type a name."
	case "name unchanged":
		return "That is the same name."
	case "absolute paths not allowed":
		return "Type a name, not a full path."
	case "path escapes the current directory":
		return "That name goes outside this folder."
	case "clipboard is empty":
		return "Copy or cut a file first."
	}
	if strings.Contains(msg, "cannot paste a folder into itself") {
		return "You can not paste a folder into itself."
	}
	if strings.Contains(msg, "cannot copy special file") {
		return "tuios can not copy that kind of file."
	}
	return "That did not work. " + capitalizeFirst(msg)
}

func capitalizeFirst(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] -= 'a' - 'A'
	}
	return string(r) + "."
}

func isPathSeparator(r rune) bool {
	return r == '/' || r == os.PathSeparator
}

// TrimTrailingSeparators drops the path separators at the end of s.
func TrimTrailingSeparators(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '/' || s[len(s)-1] == os.PathSeparator) {
		s = s[:len(s)-1]
	}
	return s
}
