package session

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

func askpassParent(pid int) (int, bool) { return procinfo.ParentPID(pid) }

func askingProgram(pid int) []string {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil || len(raw) == 0 {
		return nil
	}
	return strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
}

var pidfdOpen = unix.PidfdOpen

func askpassWatch(pid int, stop <-chan struct{}) <-chan struct{} {
	gone := make(chan struct{})
	if pid <= 0 {
		return gone
	}
	fd, err := pidfdOpen(pid, 0)
	if err != nil {
		go pollExit(pid, stop, gone)
		return gone
	}
	go func() {
		defer func() { _ = unix.Close(fd) }()
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}} //nolint:gosec // a descriptor number
		for {
			if _, err := unix.Poll(fds, -1); !errors.Is(err, unix.EINTR) {
				close(gone)
				return
			}
		}
	}()
	return gone
}
