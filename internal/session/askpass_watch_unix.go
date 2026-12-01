//go:build unix

package session

import (
	"errors"
	"syscall"
	"time"
)

var askpassPoll = 2 * time.Second

func pollExit(pid int, stop <-chan struct{}, gone chan<- struct{}) {
	t := time.NewTicker(askpassPoll)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
				close(gone)
				return
			}
		}
	}
}
