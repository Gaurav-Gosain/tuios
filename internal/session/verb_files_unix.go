//go:build !windows && !js

package session

import (
	"os"
	"syscall"
)

const oNoFollow = syscall.O_NOFOLLOW

const oNonBlock = syscall.O_NONBLOCK

func holdPartFile(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if err == syscall.ENOTSUP || err == syscall.ENOSYS {
		return nil
	}
	return err
}

func claimStalePart(f *os.File) error { return lockFileExclusive(f) }

func syncData(f *os.File) error {
	for {
		err := syscall.Fsync(int(f.Fd()))
		if err != syscall.EINTR {
			return err
		}
	}
}
