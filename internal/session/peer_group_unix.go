//go:build unix

package session

import "golang.org/x/sys/unix"

func peerGroupOf(pid int) (int, bool) {
	if pid <= 0 {
		return 0, false
	}
	pgid, err := unix.Getpgid(pid)
	return pgid, err == nil && pgid > 0
}
