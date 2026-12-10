//go:build !windows

package fileops

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

func renameNoReplace(src, dst string) error {
	if done, err := renameExclusive(src, dst); done {
		return err
	}
	err := os.Link(src, dst)
	if err == nil {
		return os.Remove(src)
	}
	if errors.Is(err, fs.ErrExist) || errors.Is(err, fs.ErrNotExist) || isCrossDevice(err) {
		return err
	}
	return checkThenRename(src, dst)
}

func isCrossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }
