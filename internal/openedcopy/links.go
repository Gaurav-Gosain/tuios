package openedcopy

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// KeepLinksInside removes each symbolic link of the copy at path that leads out
// of it. A file of another machine must not open a file of this one. It fails
// when path itself is a link.
func KeepLinksInside(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return errors.New("the copy is a link")
	}
	if !fi.IsDir() {
		return nil
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	var out []string
	err = fs.WalkDir(root.FS(), ".", func(rel string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		name := filepath.FromSlash(rel)
		if _, err := root.Stat(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			out = append(out, name)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, name := range out {
		if err := root.Remove(name); err != nil {
			return err
		}
	}
	return nil
}
