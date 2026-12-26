//go:build !windows && !js && !darwin && !dragonfly && !freebsd && !netbsd && !openbsd && !linux

package session

import (
	"context"

	"golang.org/x/sys/unix"
)

type epollSlot struct{}

func newLinuxGateWaiter(int) (func(master, wake int) (bool, error), func(), *epollSlot, error) {
	return nil, nil, nil, nil
}

func (g *readGate) runLoop(paneIO, func(func(<-chan struct{}) (bool, error), func([]byte) (int, error))) bool {
	return false
}

func (g *readGate) runLoopCtx(context.Context, paneIO, func(func(<-chan struct{}) (bool, error), func([]byte) (int, error))) bool {
	return false
}

func newGateWaiter(_, _ int) (func(master, wake int) (bool, error), func(), error) {
	return pollGate, func() {}, nil
}

func pollGate(master, wake int) (bool, error) {
	fds := []unix.PollFd{
		{Fd: int32(master), Events: unix.POLLIN}, //nolint:gosec // a descriptor number
		{Fd: int32(wake), Events: unix.POLLIN},   //nolint:gosec
	}
	if _, err := unix.Poll(fds, -1); err != nil {
		return false, err
	}
	return fds[1].Revents != 0, nil
}
