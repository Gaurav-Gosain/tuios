// Package daemonsock connects to the local daemon and its side sockets.
package daemonsock

import (
	"errors"
	"net"
	"os"
	"syscall"
	"time"
)

const timeoutLimit = 5 * time.Second

var ErrBusy = errors.New("tuios is busy and did not answer in 5 seconds. Try again.")

// Absent reports errors that allow a caller to start a daemon.
func Absent(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}

// Dial retries a full listen queue for up to five seconds.
func Dial(path string) (net.Conn, error) {
	return dial(path, timeoutLimit, false)
}

// DialTimeout also respects a shorter caller deadline.
func DialTimeout(path string, timeout time.Duration) (net.Conn, error) {
	return dial(path, min(timeout, timeoutLimit), false)
}

// ProbeLocked checks for an existing listener while the caller holds the start lock.
func ProbeLocked(path string) (net.Conn, error) {
	return dial(path, timeoutLimit, true)
}

func dial(path string, timeout time.Duration, locked bool) (net.Conn, error) {
	deadline := time.Now().Add(timeout)
	pause := 5 * time.Millisecond
	for {
		conn, err := net.DialTimeout("unix", path, time.Until(deadline))
		if err == nil {
			return conn, nil
		}
		busy := errors.Is(err, syscall.EAGAIN) || os.IsTimeout(err)
		if !busy && !locked && errors.Is(err, syscall.ECONNREFUSED) {
			busy = queueMayBeFull(path)
		}
		if !busy {
			return nil, err
		}
		time.Sleep(min(pause, time.Until(deadline)))
		if !time.Now().Before(deadline) {
			if timeout < timeoutLimit {
				return nil, os.ErrDeadlineExceeded
			}
			return nil, ErrBusy
		}
		pause = min(2*pause, 100*time.Millisecond)
	}
}
