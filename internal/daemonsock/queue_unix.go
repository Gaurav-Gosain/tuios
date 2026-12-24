//go:build darwin || linux

package daemonsock

import (
	"errors"
	"os"
	"syscall"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

// macOS also returns ECONNREFUSED for a full queue. The owner record
// survives removal and replacement of the lock file.
func darwinQueueMayBeFull(path string, locked bool) bool {
	if pid, start, ok := StartOwner(path); ok {
		if now, live := procinfo.StartTime(pid); live && now == start {
			return true
		}
	}
	if locked {
		return false
	}
	f, err := os.Open(path + ".lock")
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	defer func() { _ = f.Close() }()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil
}
