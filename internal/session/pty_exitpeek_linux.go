package session

import (
	"errors"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const canPeekExit = true

func peekExit(pid int) error {
	var info unix.Siginfo
	for {
		err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return err
	}
}

func waitForeignExit(pid int) (code, sig int) {
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		return -1, 0
	}
	defer func() { _ = unix.Close(fd) }()
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}} //nolint:gosec // a descriptor number
	for {
		if _, err := unix.Poll(fds, -1); !errors.Is(err, unix.EINTR) {
			break
		}
	}
	return pidfdExitStatus(fd, foreignReapWait)
}

const foreignReapWait = 2 * time.Second

func pidfdExitStatus(fd int, wait time.Duration) (code, sig int) {
	deadline := time.Now().Add(wait)
	for {
		info := unix.PidfdInfo{Mask: unix.PIDFD_INFO_EXIT}
		if err := unix.IoctlPidfdInfo(fd, &info); err != nil {
			return -1, 0
		}
		if info.Mask&unix.PIDFD_INFO_EXIT != 0 {
			ws := syscall.WaitStatus(info.Exit_code) //nolint:gosec // a wait status
			if ws.Signaled() {
				return -1, int(ws.Signal())
			}
			return ws.ExitStatus(), 0
		}
		if time.Now().After(deadline) {
			return -1, 0
		}
		time.Sleep(10 * time.Millisecond)
	}
}
