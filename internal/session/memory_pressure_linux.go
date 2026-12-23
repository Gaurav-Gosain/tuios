package session

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func watchPressure(ctx context.Context, stalled func(), notify func(bool)) {
	if err := watchPSI(ctx, stalled, notify); err != nil && ctx.Err() == nil {
		LogError("Cannot monitor memory pressure (%v). Checking MemAvailable instead.", err)
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			if mem, ok := readMemory(); ok {
				if mem.low() {
					stalled()
				}
				notify(mem.low())
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}
}

func writePressureTrigger(w io.Writer, trigger string) error {
	// Linux counts the final NUL in the size of a PSI trigger.
	_, err := io.WriteString(w, trigger+"\x00")
	return err
}

func watchPSI(ctx context.Context, stalled func(), notify func(bool)) error {
	wake, stop, err := os.Pipe()
	if err != nil {
		return err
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
			return err
		}
		defer f.Close()
		if err := writePressureTrigger(f, trigger); err != nil {
			return err
		}
		fds = append(fds, unix.PollFd{Fd: int32(f.Fd()), Events: unix.POLLPRI})
	}
	var episode psiEpisode
	for ctx.Err() == nil {
		n, err := unix.Poll(fds, episode.timeout(time.Now()))
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if fds[0].Revents != 0 {
			return nil
		}
		if n == 0 {
			episode.recover(time.Now(), notify)
			continue
		}
		if (fds[1].Revents|fds[2].Revents)&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
			return errors.New("the memory pressure file stopped reporting events")
		}
		stalled()
		episode.event(time.Now(), fds[2].Revents&unix.POLLPRI != 0, notify)
	}
	return nil
}

type psiEpisode struct{ last time.Time }

const pressureQuiet = 30 * time.Second

func (p *psiEpisode) timeout(now time.Time) int {
	if p.last.IsZero() {
		return -1
	}
	return int(max(0, (pressureQuiet-now.Sub(p.last)+time.Millisecond-1)/time.Millisecond))
}

func (p *psiEpisode) recover(now time.Time, notify func(bool)) {
	if !p.last.IsZero() && now.Sub(p.last) >= pressureQuiet {
		p.last = time.Time{}
		notify(false)
	}
}

func (p *psiEpisode) event(now time.Time, high bool, notify func(bool)) {
	p.recover(now, notify)
	p.last = now
	if high {
		notify(true)
	}
}
