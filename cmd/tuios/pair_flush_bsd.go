//go:build darwin || freebsd || openbsd

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func dropTypedInput(f *os.File) error {
	const read = 1
	return unix.IoctlSetPointerInt(int(f.Fd()), unix.TIOCFLUSH, read)
}
