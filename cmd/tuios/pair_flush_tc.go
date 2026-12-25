//go:build linux || aix

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func dropTypedInput(f *os.File) error {
	return unix.IoctlSetInt(int(f.Fd()), unix.TCFLSH, unix.TCIFLUSH)
}
