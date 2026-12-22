package session

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// ErrDaemonStarting reports that another process holds the start lock, so it is
// mid-way through binding the socket. The caller has nothing to fix: waiting for
// the socket is the whole remedy.
var ErrDaemonStarting = errors.New("another TUIOS daemon is starting")

const (
	startLockWait  = 200 * time.Millisecond
	startLockRetry = 10 * time.Millisecond
)

func startLockPath(socketPath string) string {
	return socketPath + ".lock"
}

func startOwnerPath(socketPath string) string {
	return socketPath + ".owner"
}

func acquireStartLock(socketPath string) (*os.File, error) {
	f, err := os.OpenFile(startLockPath(socketPath), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, errfmt.Errorf("failed to open daemon start lock: %w", err)
	}
	for end := time.Now().Add(startLockWait); ; time.Sleep(startLockRetry) {
		err = lockFileExclusive(f)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, ErrDaemonStarting) || time.Now().After(end) || isDaemonRunningAt(socketPath) {
			_ = f.Close()
			return nil, err
		}
	}
}

func (d *Daemon) writeStartOwner(socketPath string) {
	if d.sharedProcess {
		return
	}
	path := startOwnerPath(socketPath)
	start, ok := processStartTime(os.Getpid())
	if !ok {
		_ = os.Remove(path)
		return
	}
	text := strconv.Itoa(os.Getpid()) + " " + strconv.FormatUint(start, 10)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		LogError("Failed to record which process is the daemon: %v", err)
	}
}

func startOwner(socketPath string) (pid int, start uint64, ok bool) {
	data, err := os.ReadFile(startOwnerPath(socketPath))
	if err != nil {
		return 0, 0, false
	}
	p, s, _ := strings.Cut(strings.TrimSpace(string(data)), " ")
	pid, err = strconv.Atoi(p)
	if err != nil || pid <= 1 {
		return 0, 0, false
	}
	start, err = strconv.ParseUint(s, 10, 64)
	return pid, start, err == nil
}

func pidFileOf(socketPath string) int {
	data, err := os.ReadFile(socketPath + ".pid")
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return pid
}

// ProvedDaemon reports whether process pid is the daemon of socketPath. It is
// when the process holds the start lock now, or when it is the process that
// recorded itself while it held the lock, by its id and its start time. The
// pid file proves nothing: its process can have ended, and the system can have
// given the id to another program.
func ProvedDaemon(socketPath string, pid int) bool {
	if socketPath == "" || pid <= 1 {
		return false
	}
	if holdsFileLock(pid, startLockPath(socketPath)) {
		return true
	}
	owner, start, ok := startOwner(socketPath)
	if !ok || owner != pid {
		return false
	}
	now, ok := processStartTime(pid)
	return ok && now == start
}

// LiveDaemonPID returns the id of the process that is proved to be the daemon
// of socketPath, or 0. It finds a daemon that runs but does not answer on its
// socket. It never takes the start lock.
func LiveDaemonPID(socketPath string) int {
	owner, _, _ := startOwner(socketPath)
	for _, pid := range []int{owner, pidFileOf(socketPath)} {
		if ProvedDaemon(socketPath, pid) {
			return pid
		}
	}
	return 0
}

// WatchProcess looks at process pid now and returns a call that reports whether
// that process ended. A later process with the same id does not count as it.
func WatchProcess(pid int) (ended func() bool) {
	start, ok := processStartTime(pid)
	return func() bool {
		now, live := processStartTime(pid)
		return !ok || !live || now != start
	}
}

// DaemonLockHeld reports whether some process holds the start lock of
// socketPath, so a daemon runs or starts there.
func DaemonLockHeld(socketPath string) bool {
	if socketPath == "" {
		return false
	}
	f, err := os.OpenFile(startLockPath(socketPath), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	return errors.Is(lockFileExclusive(f), ErrDaemonStarting)
}

func (d *Daemon) releaseStartLock() {
	if d.startLock == nil {
		return
	}
	_ = d.startLock.Close()
	d.startLock = nil
}
