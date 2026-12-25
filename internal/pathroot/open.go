package pathroot

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ErrLink is the error of a path that goes through a link, or whose folders
// changed while the path was opened.
var ErrLink = errors.New("a part of the path is a link")

var testMoment func(moment, name string)

func reached(moment, name string) {
	if testMoment != nil {
		testMoment(moment, name)
	}
}

func openStep(cur *os.Root, name string) (*os.Root, error) {
	li, err := cur.Lstat(name)
	if err != nil {
		return nil, err
	}
	if li.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return nil, &fs.PathError{Op: "open", Path: name, Err: ErrLink}
	}
	if !li.IsDir() {
		return nil, &fs.PathError{Op: "open", Path: name, Err: syscall.ENOTDIR}
	}
	reached("checked", name)
	next, err := cur.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	ni, err := next.Stat(".")
	if err == nil && !os.SameFile(li, ni) {
		err = &fs.PathError{Op: "open", Path: name, Err: ErrLink}
	}
	if err != nil {
		_ = next.Close()
		return nil, err
	}
	reached("opened", name)
	return next, nil
}

func walk(root *os.Root, dir string, step func(*os.Root, string) (*os.Root, error)) (*os.Root, error) {
	cur, err := root.OpenRoot(".")
	if err != nil || dir == "." {
		return cur, err
	}
	for name := range strings.SplitSeq(dir, string(filepath.Separator)) {
		next, err := step(cur, name)
		_ = cur.Close()
		if err != nil {
			return nil, err
		}
		cur = next
	}
	return cur, nil
}

// OpenParent opens the folder that holds rel and returns it with the last part
// of rel. It opens one folder at a time from root and follows no link, so what
// the caller does in the folder happens there, also when somebody replaces a
// folder of the path at the same time. The caller resolves the links of the
// path first. The last part itself may be a link.
func OpenParent(root *os.Root, rel string) (parent *os.Root, base string, err error) {
	rel = filepath.Clean(rel)
	parent, err = walk(root, filepath.Dir(rel), openStep)
	return parent, filepath.Base(rel), err
}

// OpenFile is root.OpenFile that follows no link, also not in the last part.
func OpenFile(root *os.Root, rel string, flag int, perm fs.FileMode) (*os.File, error) {
	dir, base, err := OpenParent(root, rel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	return OpenFileIn(dir, base, flag, perm)
}

// OpenFileIn opens the file base in dir and follows no link.
func OpenFileIn(dir *os.Root, base string, flag int, perm fs.FileMode) (*os.File, error) {
	if flag&os.O_CREATE != 0 {
		f, err := dir.OpenFile(base, flag|os.O_EXCL, perm)
		if err == nil || flag&os.O_EXCL != 0 || !errors.Is(err, fs.ErrExist) {
			return f, err
		}
	}
	li, err := dir.Lstat(base)
	if err != nil {
		return nil, err
	}
	linked := &fs.PathError{Op: "open", Path: base, Err: ErrLink}
	if li.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return nil, linked
	}
	f, err := dir.OpenFile(base, flag&^(os.O_CREATE|os.O_TRUNC), perm)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && !os.SameFile(li, fi) {
		err = linked
	}
	if err == nil && flag&os.O_TRUNC != 0 {
		err = f.Truncate(0)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// MkdirAll is root.MkdirAll that follows no link.
func MkdirAll(root *os.Root, rel string, perm fs.FileMode) error {
	dir, err := walk(root, filepath.Clean(rel), func(cur *os.Root, name string) (*os.Root, error) {
		next, err := openStep(cur, name)
		if !errors.Is(err, fs.ErrNotExist) {
			return next, err
		}
		if err := cur.Mkdir(name, perm); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		return openStep(cur, name)
	})
	if err != nil {
		return err
	}
	return dir.Close()
}

// Rename is root.Rename that follows no link in the folders of either path.
func Rename(root *os.Root, from, to string) error {
	src, a, err := OpenParent(root, from)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	if filepath.Dir(filepath.Clean(from)) == filepath.Dir(filepath.Clean(to)) {
		return src.Rename(a, filepath.Base(filepath.Clean(to)))
	}
	dst, b, err := OpenParent(root, to)
	if err != nil {
		return err
	}
	defer func() { _ = dst.Close() }()
	return RenameAcross(src, a, dst, b)
}
