package session

import (
	"context"
	"os"

	"golang.org/x/sys/unix"
)

func watchPressure(ctx context.Context, _ func(), notify func(bool)) {
	const (
		memoryStatus = -14
		normal       = 1
		warning      = 2
		critical     = 4
	)
	kq, err := unix.Kqueue()
	if err != nil {
		return
	}
	defer unix.Close(kq)
	unix.CloseOnExec(kq)
	wake, stop, err := os.Pipe()
	if err != nil {
		return
	}
	defer wake.Close()
	cancel := context.AfterFunc(ctx, func() { stop.Close() })
	defer func() {
		if cancel() {
			stop.Close()
		}
	}()
	changes := []unix.Kevent_t{
		{Filter: memoryStatus, Flags: unix.EV_ADD | unix.EV_CLEAR, Fflags: normal | warning | critical},
		{Filter: unix.EVFILT_READ, Ident: uint64(wake.Fd()), Flags: unix.EV_ADD},
	}
	var events [1]unix.Kevent_t
	for ctx.Err() == nil {
		n, err := unix.Kevent(kq, changes, events[:], nil)
		if err == unix.EINTR {
			continue
		}
		changes = nil
		if err != nil || n == 0 || events[0].Flags&unix.EV_ERROR != 0 || events[0].Filter != memoryStatus {
			return
		}
		notify(events[0].Fflags&(warning|critical) != 0)
	}
}
