//go:build darwin || dragonfly || freebsd

package ttymode

import "golang.org/x/sys/unix"

const (
	getMode     = unix.TIOCGETA
	setMode     = unix.TIOCSETA
	setModeDrop = unix.TIOCSETAF
)
