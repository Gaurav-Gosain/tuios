//go:build unix

package main

import (
	"errors"
	"os"
	"syscall"
)

func lockUpdate(dir string) (func(), error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, updateWriteError(dir, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, &diagnosticError{
				What: "Another process has locked the installation folder.",
				Fix:  "Wait for it to finish and run 'tuios update' again.",
				Err:  err,
			}
		}
		return nil, updateWriteError(dir, err)
	}
	return func() { _ = f.Close() }, nil
}
