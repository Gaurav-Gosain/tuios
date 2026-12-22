package review

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

const (
	linkMode       = "120000"
	workTreeDirMax = 128
)

type cachedDir struct {
	root *os.Root
	err  error
}

type workTree struct {
	top    string
	root   *os.Root
	dir    string
	in     *os.Root
	dirErr error
	dirs   map[string]cachedDir
}

func openWorkTree(top string) (*workTree, error) {
	root, err := os.OpenRoot(top)
	if err != nil {
		return nil, err
	}
	return &workTree{top: top, root: root, dir: ".", in: root, dirs: map[string]cachedDir{}}, nil
}

func (w *workTree) close() {
	w.leave()
	for _, d := range w.dirs {
		if d.root != nil && d.root != w.root {
			_ = d.root.Close()
		}
	}
	clear(w.dirs)
	_ = w.root.Close()
}

func (w *workTree) leave() {
	if w.in != nil && w.in != w.root {
		if _, cached := w.dirs[w.dir]; !cached {
			_ = w.in.Close()
		}
	}
	w.in = nil
}

func (w *workTree) enter(dir string) (*os.Root, error) {
	if dir == w.dir {
		return w.in, w.dirErr
	}
	w.leave()
	w.dir = dir
	if dir == "." {
		w.in, w.dirErr = w.root, nil
		return w.in, nil
	}
	if d, ok := w.dirs[dir]; ok {
		w.in, w.dirErr = d.root, d.err
		return w.in, w.dirErr
	}
	w.in, w.dirErr = w.root.OpenRoot(filepath.FromSlash(dir))
	if w.dirErr != nil && !errors.Is(w.dirErr, fs.ErrNotExist) {
		if rel, err := w.resolve(dir); err == nil {
			w.in, w.dirErr = w.root.OpenRoot(rel)
		}
	}
	if len(w.dirs) < workTreeDirMax {
		w.dirs[dir] = cachedDir{root: w.in, err: w.dirErr}
	}
	return w.in, w.dirErr
}

func (w *workTree) resolve(dir string) (string, error) {
	full, err := InsideRoot(w.top, dir)
	if err != nil {
		return "", err
	}
	top, err := filepath.EvalSymlinks(w.top)
	if err != nil {
		return "", err
	}
	return filepath.Rel(top, full)
}

func (w *workTree) stat(p string) (fingerprint, bool) {
	in, err := w.enter(path.Dir(p))
	if err != nil {
		return fingerprint{}, false
	}
	fi, err := in.Lstat(path.Base(p))
	if err != nil {
		return fingerprint{}, false
	}
	fp := fingerprint{size: fi.Size(), mtime: fi.ModTime().UnixNano()}
	fillSys(&fp, fi)
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		fp.mode = linkMode
	case fi.Mode().IsRegular() && fi.Mode()&0o111 != 0:
		fp.mode = "100755"
	case fi.Mode().IsRegular():
		fp.mode = "100644"
	default:
		return fingerprint{}, false
	}
	return fp, true
}

func (w *workTree) read(p, mode string, limit int64) ([]byte, error) {
	in, err := w.enter(path.Dir(p))
	if err != nil {
		return nil, err
	}
	name := path.Base(p)
	if mode == linkMode {
		t, err := in.Readlink(name)
		return []byte(t), err
	}
	for range 3 {
		b, same, err := readRegular(in, name, limit)
		if err != nil || same {
			return b, err
		}
	}
	return nil, errfmt.Errorf("%s changes while it is read", p)
}

func readRegular(in *os.Root, name string, limit int64) (b []byte, same bool, err error) {
	at, err := in.Lstat(name)
	if err != nil {
		return nil, false, err
	}
	if !at.Mode().IsRegular() {
		return nil, false, errfmt.Errorf("%s is not a regular file", name)
	}
	f, err := in.OpenFile(name, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !os.SameFile(at, fi) {
		return nil, false, err
	}
	b, err = readCapped(f, fi.Size(), limit)
	return b, true, err
}
