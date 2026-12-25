//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !windows

package pidwait

import (
	"context"
	"os"
	"syscall"
)

// Polls is true: this platform checks the process once a second.
const Polls = true

func wait(ctx context.Context, pid int, same func() bool) error {
	return pollWait(ctx, pid, func(id int) bool { return alive(id) && same() })
}

func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}
