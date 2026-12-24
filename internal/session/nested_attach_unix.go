//go:build unix

package session

import (
	"os"
	"syscall"
)

func stdinIsTerminal(path string) bool {
	in, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	want, err := os.Stat(path)
	if err != nil {
		return false
	}
	a, ok1 := in.Sys().(*syscall.Stat_t)
	b, ok2 := want.Sys().(*syscall.Stat_t)
	if !ok1 || !ok2 || in.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	return a.Rdev == b.Rdev
}

func isTerminalDevice(path string, tty int64) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode()&os.ModeCharDevice != 0 && int64(st.Rdev) == tty //nolint:gosec,unconvert // the type differs by system
}
