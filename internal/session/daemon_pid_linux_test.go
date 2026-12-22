package session

import (
	"net"
	"os"
	"os/exec"
	"strconv"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestDaemonPIDIsTheProcessOnTheSocket checks a pid file whose number names a
// different process, as the file of a daemon in another pid namespace does.
// kill-server signals the number GetDaemonPID returns.
func TestDaemonPIDIsTheProcessOnTheSocket(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	socketPath, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	other := exec.Command("sleep", "60")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = other.Process.Kill()
		_ = other.Wait()
	})
	if err := os.WriteFile(socketPath+".pid", []byte(strconv.Itoa(other.Process.Pid)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := GetDaemonPID(); got != os.Getpid() {
		t.Fatalf("the daemon on the socket is process %d, but GetDaemonPID returned %d (the other process is %d)", os.Getpid(), got, other.Process.Pid)
	}
}
