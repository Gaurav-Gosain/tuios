//go:build darwin || freebsd || openbsd || netbsd || dragonfly || linux

package hostinput

import (
	"golang.org/x/sys/unix"
)

func waiting(f interface{ Fd() uintptr }) int {
	n, _ := unix.IoctlGetInt(int(f.Fd()), fionread)
	return n
}

const waitsForReadiness = true
