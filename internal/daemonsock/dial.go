// Package daemonsock connects to the local daemon and its side sockets.
package daemonsock

import (
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

const Timeout = 5 * time.Second

var ErrBusy = errors.New("tuios is busy and did not answer in 5 seconds. Try again")

// Absent reports errors that allow a caller to start a daemon.
func Absent(err error) bool {
	return errors.Is(err, syscall.ENOENT) || Refused(err)
}

// Refused reports that no process listens at the address. Windows reports its
// own number for this, WSAECONNREFUSED, also when the socket file is missing.
func Refused(err error) bool {
	const wsaRefused = syscall.Errno(10061)
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, wsaRefused)
}

// Dial retries a full listen queue for up to five seconds.
func Dial(path string) (net.Conn, error) {
	return dial(path, Timeout, false)
}

// DialTimeout also respects a shorter caller deadline.
func DialTimeout(path string, timeout time.Duration) (net.Conn, error) {
	return dial(path, min(timeout, Timeout), false)
}

// ProbeLocked checks for an existing listener while the caller holds the start lock.
func ProbeLocked(path string) (net.Conn, error) {
	return dial(path, Timeout, true)
}

func dial(path string, timeout time.Duration, locked bool) (net.Conn, error) {
	deadline := time.Now().Add(timeout)
	pause := 5 * time.Millisecond
	for {
		conn, err := net.DialTimeout("unix", path, time.Until(deadline))
		if err == nil {
			return conn, nil
		}
		if !retryDial(path, err, locked, queueMayBeFull) {
			return nil, err
		}
		time.Sleep(min(pause, time.Until(deadline)))
		if !time.Now().Before(deadline) {
			if timeout < Timeout {
				return nil, os.ErrDeadlineExceeded
			}
			return nil, ErrBusy
		}
		pause = min(2*pause, 100*time.Millisecond)
	}
}

func retryDial(path string, err error, locked bool, full func(string, bool) bool) bool {
	if errors.Is(err, syscall.EAGAIN) || os.IsTimeout(err) {
		return true
	}
	if !Refused(err) {
		return false
	}
	for _, suffix := range []string{".link", ".link-human", ".herdr"} {
		if strings.HasSuffix(path, suffix) {
			return false
		}
	}
	return full(path, locked)
}
