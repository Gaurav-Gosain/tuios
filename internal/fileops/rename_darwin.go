package fileops

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func renameExclusive(src, dst string) (done bool, err error) {
	err = unix.RenamexNp(src, dst, unix.RENAME_EXCL)
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) {
		return false, nil
	}
	if err != nil {
		return true, &os.LinkError{Op: "rename", Old: src, New: dst, Err: err}
	}
	return true, nil
}
