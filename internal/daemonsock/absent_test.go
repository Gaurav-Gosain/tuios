package daemonsock

import (
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestAMissingDaemonReadsAsAbsent(t *testing.T) {
	dir, err := os.MkdirTemp("", "ds")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	missing := filepath.Join(dir, "missing.sock")
	if _, err := Dial(missing); !Absent(err) {
		t.Errorf("a path with no socket gave %v, want an absent daemon", err)
	}

	stale := filepath.Join(dir, "stale.sock")
	l, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = l.Close()
	if _, err := Dial(stale); !Absent(err) {
		t.Errorf("a socket with no listener gave %v, want an absent daemon", err)
	}

	windows := &net.OpError{Op: "dial", Err: &os.SyscallError{Syscall: "connect", Err: syscall.Errno(10061)}}
	if !Refused(windows) || !Absent(windows) {
		t.Error("the refused number of Windows did not read as an absent daemon")
	}
	if Absent(ErrBusy) || Absent(syscall.EACCES) {
		t.Error("a busy or closed daemon read as absent")
	}
}
