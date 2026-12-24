package daemonsock

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

func TestDarwinQueueRefusal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tuios.sock")
	lock, err := os.Create(path + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		suffix        string
		err           error
		locked, retry bool
	}{
		{"", syscall.ECONNREFUSED, false, true},
		{"", syscall.ECONNREFUSED, true, false},
		{".link", syscall.ECONNREFUSED, false, false},
		{".link-human", syscall.ECONNREFUSED, false, false},
		{".herdr", syscall.ECONNREFUSED, false, false},
		{"", syscall.ENOENT, false, false},
		{"", syscall.EACCES, false, false},
		{"", syscall.EAGAIN, true, true},
		{"", os.ErrDeadlineExceeded, false, true},
	} {
		if got := retryDial(path+tc.suffix, &net.OpError{Op: "dial", Err: tc.err}, tc.locked, darwinQueueMayBeFull); got != tc.retry {
			t.Errorf("%+v: retry = %v", tc, got)
		}
	}
	if err := os.Remove(path + ".lock"); err != nil {
		t.Fatal(err)
	}
	pid := os.Getpid()
	start, ok := procinfo.StartTime(pid)
	if !ok {
		t.Fatal("missing process start time")
	}
	if err := os.WriteFile(path+".owner", fmt.Appendf(nil, "%d %d", pid, start), 0600); err != nil {
		t.Fatal(err)
	}
	for _, locked := range []bool{false, true} {
		if !retryDial(path, syscall.ECONNREFUSED, locked, darwinQueueMayBeFull) {
			t.Errorf("lost live owner after unlink, locked=%t", locked)
		}
	}
}
