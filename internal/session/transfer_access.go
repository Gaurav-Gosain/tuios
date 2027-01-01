package session

import (
	"io/fs"
	"os"
	"path/filepath"
)

type access struct {
	cs   *connState
	tree *fileFS
	pane string
}

func paneRefused(path, pane string) *verbError {
	return verbErrDetail(ErrVerbForbidden, echoName(path)+" is outside the pane's folder "+echoName(pane)+", and the files grant reaches only that.", "Nothing was read or written there. A link inside the folder does not reach out of it.")
}

func (a access) paneFS() (fileFS, *verbError) {
	dir := a.pane
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || realPath(dir) != dir {
		return fileFS{}, paneRefused(dir, a.pane)
	}
	r, err := openRealDir(dir, false)
	if err != nil {
		return fileFS{}, fileError("open", a.pane, err)
	}
	return fileFS{root: r, dir: dir}, nil
}

func (d *Daemon) accCheckRead(a access, path string) *verbError {
	if a.pane != "" {
		if !pathUnder(realPath(path), a.pane) {
			return paneRefused(path, a.pane)
		}
		return nil
	}
	return d.checkLinkRead(a.cs, path)
}

func (d *Daemon) openCopySource(cs *connState, path, root string) (*os.File, fs.FileInfo, *verbError, error) {
	if root == "" {
		return d.openLinkRead(cs, path)
	}
	dir, v := expandPath(root)
	if v != nil {
		return nil, nil, v, nil
	}
	if v := d.checkLinkRead(cs, dir); v != nil {
		return nil, nil, v, nil
	}
	r, err := openRealDir(dir, false)
	if err != nil {
		return nil, nil, nil, err
	}
	tree := &fileFS{root: r, dir: dir, held: &heldDir{}}
	defer tree.Close()
	return d.accOpenRead(access{cs: cs, tree: tree}, path)
}

func (d *Daemon) accOpenRead(a access, path string) (*os.File, fs.FileInfo, *verbError, error) {
	if v := d.accCheckRead(a, path); v != nil {
		return nil, nil, v, nil
	}
	tree := a.tree
	if tree == nil && a.pane != "" {
		f, v := a.paneFS()
		if v != nil {
			return nil, nil, v, nil
		}
		f.held = &heldDir{}
		tree = &f
		defer tree.Close()
	}
	if tree == nil {
		parent := filepath.Dir(path)
		r, err := openRealDir(parent, false)
		if err != nil {
			return nil, nil, nil, err
		}
		tree = &fileFS{root: r, dir: parent, held: &heldDir{}}
		defer tree.Close()
	}
	f, fi, err := openRegularIn(*tree, path)
	if err != nil {
		return nil, nil, nil, err
	}
	if a.cs != nil && a.cs.viaLink {
		if v := d.checkOpenedSource(a.cs, f, path, tree); v != nil {
			_ = f.Close()
			return nil, nil, v, nil
		}
	}
	return f, fi, nil, nil
}

func (d *Daemon) accWalkRoot(a access, path string) (string, *verbError) {
	if verr := d.accCheckRead(a, path); verr != nil {
		return "", verr
	}
	if a.pane != "" && !pathUnder(path, a.pane) {
		return "", paneRefused(path, a.pane)
	}
	return path, nil
}

func (d *Daemon) accWriteFS(a access, paths ...string) (fileFS, *verbError) {
	return d.accWriteFSIn(a, nil, paths...)
}

func (d *Daemon) accWriteFSIn(a access, rd *realDirs, paths ...string) (fileFS, *verbError) {
	if a.pane == "" {
		return d.linkWriteFSIn(a.cs, rd, paths...)
	}
	dir := a.pane
	for _, p := range paths {
		if !pathUnder(rd.parent(p), dir) {
			return fileFS{}, paneRefused(p, a.pane)
		}
	}
	return a.paneFS()
}
