package daemonsock

import (
	"errors"
	"os"
	"strings"
	"syscall"
)

// macOS also returns ECONNREFUSED for a full queue. A daemon holds its
// start lock for the lifetime of all its listeners.
func queueMayBeFull(path string) bool {
	for _, suffix := range []string{".link", ".link-human", ".herdr"} {
		path = strings.TrimSuffix(path, suffix)
	}
	f, err := os.Open(path + ".lock")
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	defer func() { _ = f.Close() }()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil
}
