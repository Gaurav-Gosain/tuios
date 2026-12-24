package ttymode

import "golang.org/x/sys/unix"

const (
	getMode     = unix.TCGETS
	setMode     = unix.TCSETS
	setModeDrop = unix.TCSETSF
)
