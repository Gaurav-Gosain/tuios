//go:build darwin || freebsd || openbsd || netbsd || dragonfly || linux

package hostinput

import (
	"golang.org/x/sys/unix"
	"os"
)

func waiting(f *os.File) int {
	n, _ := unix.IoctlGetInt(int(f.Fd()), fionread)
	return n
}

const waitsForReadiness = true
