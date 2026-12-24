package session

import (
	"net"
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
	if !isDaemonRunningAt(path) {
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
	if err.Error() != "tuios is busy and did not answer in 5 seconds. Try again." {
		t.Fatal(err)
	}
}
