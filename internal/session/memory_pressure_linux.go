package session

import (
	"context"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func watchPressure(ctx context.Context, stalled func(), notify func(bool)) {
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
	fds := []unix.PollFd{{Fd: int32(wake.Fd()), Events: unix.POLLIN}}
	for _, trigger := range []string{"some 20000 2000000", "some 200000 2000000"} {
		f, err := os.OpenFile("/proc/pressure/memory", os.O_RDWR|unix.O_NONBLOCK, 0)
		if err != nil {
			return
		}
		defer f.Close()
		if _, err := f.WriteString(trigger); err != nil {
			return
		}
		fds = append(fds, unix.PollFd{Fd: int32(f.Fd()), Events: unix.POLLPRI})
	}
	var episode psiEpisode
	for ctx.Err() == nil {
		_, err := unix.Poll(fds, -1)
		if err == unix.EINTR {
			continue
		}
		if err != nil || fds[0].Revents != 0 {
			return
		}
		if (fds[1].Revents|fds[2].Revents)&unix.POLLPRI == 0 {
			return
		}
		stalled()
		episode.event(time.Now(), fds[2].Revents&unix.POLLPRI != 0, notify)
	}
}

type psiEpisode struct{ last time.Time }

func (p *psiEpisode) event(now time.Time, high bool, notify func(bool)) {
	if !p.last.IsZero() && now.Sub(p.last) >= 30*time.Second {
		notify(false)
	}
	p.last = now
	if high {
		notify(true)
	}
}
