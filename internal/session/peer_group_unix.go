//go:build unix

package session

import "golang.org/x/sys/unix"

var daemonSession, _ = unix.Getsid(0)

func peerGroupOf(pid int) (int, bool) {
	if pid <= 0 {
		return 0, false
	}
	if sid, err := unix.Getsid(pid); err == nil && sid > 0 && sid != daemonSession {
		return -sid, true
	}
	pgid, err := unix.Getpgid(pid)
	return pgid, err == nil && pgid > 0
}
