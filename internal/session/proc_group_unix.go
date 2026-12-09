//go:build unix

package session

import "golang.org/x/sys/unix"

func procGroupOf(pid int) (pgid, sid int, ok bool) {
	pgid, err := unix.Getpgid(pid)
	if err != nil || pgid <= 0 {
		return 0, 0, false
	}
	sid, err = unix.Getsid(pid)
	if err != nil || sid <= 0 {
		return 0, 0, false
	}
	return pgid, sid, true
}
