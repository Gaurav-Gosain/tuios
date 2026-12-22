package session

import (
	"errors"
	"os"
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// ErrDaemonStarting reports that another process holds the start lock, so it is
// mid-way through binding the socket. The caller has nothing to fix: waiting for
// the socket is the whole remedy.
var ErrDaemonStarting = errors.New("another TUIOS daemon is starting")

func startLockPath(socketPath string) string {
	return socketPath + ".lock"
}

func acquireStartLock(socketPath string) (*os.File, error) {
	f, err := os.OpenFile(startLockPath(socketPath), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, errfmt.Errorf("failed to open daemon start lock: %w", err)
	}
	if err := lockFileExclusive(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// LiveDaemonPID returns the process id of the daemon that holds the start lock
// of socketPath, or 0 when no daemon holds it. A daemon keeps the lock until it
// ends, so this finds one that runs but cannot be reached on its socket.
func LiveDaemonPID(socketPath string) int {
	if socketPath == "" {
		return 0
	}
	f, err := os.OpenFile(startLockPath(socketPath), os.O_RDWR, 0)
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	if !errors.Is(lockFileExclusive(f), ErrDaemonStarting) {
		return 0
	}
	data, err := os.ReadFile(socketPath + ".pid")
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		return 0
	}
	return pid
}

func (d *Daemon) releaseStartLock() {
	if d.startLock == nil {
		return
	}
	_ = d.startLock.Close()
	d.startLock = nil
}
