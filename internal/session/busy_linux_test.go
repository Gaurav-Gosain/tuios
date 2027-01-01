package session

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func fullDaemonQueue(t *testing.T, path string) *net.UnixListener {
	t.Helper()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	raw, err := l.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var listenErr error
	if err := raw.Control(func(fd uintptr) { listenErr = syscall.Listen(int(fd), 0) }); err != nil {
		t.Fatal(err)
	}
	if listenErr != nil {
		t.Fatal(listenErr)
	}
	first, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	return l
}

func TestDaemonRunningWithFullQueue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	l := fullDaemonQueue(t, path)
	drained := make(chan struct{})
	timer := time.AfterFunc(50*time.Millisecond, func() {
		if c, err := l.Accept(); err == nil {
			_ = c.Close()
			close(drained)
		}
	})
	defer timer.Stop()
	if running, err := DaemonAvailableAt(path, time.Second); err != nil || !running {
		t.Fatal("reported a stopped daemon while the queue was full")
	}
	select {
	case <-drained:
	case <-time.After(time.Second):
		t.Fatal("listener did not accept the first connection")
	}
	_ = l.SetDeadline(time.Now().Add(time.Second))
	c, err := l.Accept()
	if err != nil {
		t.Fatal("probe did not reconnect:", err)
	}
	_ = c.Close()
}

func TestFullQueueDoesNotStartAnotherDaemon(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	path, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	fullDaemonQueue(t, path)
	err = EnsureDaemonRunningWith("test", nil)
	if err == nil {
		StopInProcessDaemon()
		t.Fatal("started another daemon")
	}
	if err.Error() != "tuios is busy and did not answer in 5 seconds. Try again" {
		t.Fatal(err)
	}
}

func TestFullQueueBoundsStartLockWait(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tuios.sock")
	lock, err := acquireStartLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	fullDaemonQueue(t, path)
	start := time.Now()
	if _, err := acquireStartLock(path); !errors.Is(err, ErrDaemonStarting) {
		t.Fatalf("lock: %v", err)
	}
	if elapsed := time.Since(start); elapsed > startLockWait+200*time.Millisecond {
		t.Fatalf("lock wait took %s", elapsed)
	}
}

func TestDaemonWaitRetriesUnknown(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	path, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	l := fullDaemonQueue(t, path)
	start := time.Now()
	if running, err := WaitForDaemon(100 * time.Millisecond); running || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("full queue: %t, %v", running, err)
	}
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond || elapsed > 500*time.Millisecond {
		t.Fatalf("wait took %s", elapsed)
	}
	if os.Getuid() == 0 {
		return
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if IsDaemonRunning() {
		t.Fatal("permission denied reported as running")
	}
	if running, err := DaemonAvailable(); running || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("permission denied: %t, %v", running, err)
	}
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	timer := time.AfterFunc(70*time.Millisecond, func() { _ = os.Chmod(path, 0600) })
	defer timer.Stop()
	if running, err := WaitForDaemon(time.Second); !running || err != nil {
		t.Fatalf("after restoring access: %t, %v", running, err)
	}
}

func TestDaemonStartReleasesLockOnPIDError(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	path, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".pid", 0700); err != nil {
		t.Fatal(err)
	}
	d := NewDaemon(&DaemonConfig{})
	defer d.cancel()
	if err := d.Start(); !errors.Is(err, syscall.EISDIR) {
		t.Fatalf("PID write: %v", err)
	}
	if d.startLock != nil || DaemonLockHeld(path) || d.listener != nil {
		t.Fatal("failed start retained the lock or listener")
	}
}

func TestDaemonPollBoundsHandshake(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	path, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	start := time.Now()
	if _, err := DialVerbClientUntil("test", start.Add(50*time.Millisecond)); err == nil || time.Since(start) > 500*time.Millisecond {
		t.Fatalf("silent listener: %s, %v", time.Since(start), err)
	}
}
