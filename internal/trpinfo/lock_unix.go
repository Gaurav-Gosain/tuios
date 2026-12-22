//go:build !windows && !js

package trpinfo

import (
	"errors"
	"os"
	"syscall"
)

func holdRecord(path string) *os.File {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			return f
		}
	}
}

func recordHeld(f *os.File) bool {
	return errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}
