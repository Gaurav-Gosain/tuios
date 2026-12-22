//go:build unix

package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// TestBreakKillServerStopsAProcessThatIsNotTheDaemon: kill-server sends
// SIGTERM to the pid that LiveDaemonPID gives when the socket does not answer
// (cmd/tuios/session_commands.go runKillDaemon). LiveDaemonPID trusts the pid
// file whenever any process holds the start lock. A daemon that starts holds
// the lock before it writes its own pid file (daemon.go Start), so the pid
// file is still the one of the daemon before it. That daemon was killed, and
// the system gave its pid to another program.
func TestBreakKillServerStopsAProcessThatIsNotTheDaemon(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "tuios.sock")
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Skip("no sleep: ", err)
	}
	t.Cleanup(func() { _ = other.Process.Kill(); _ = other.Wait() })
	if err := os.WriteFile(sock+".pid", []byte(strconv.Itoa(other.Process.Pid)), 0o600); err != nil {
		t.Fatal(err)
	}
	lock, err := acquireStartLock(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })

	if pid := LiveDaemonPID(sock); pid == other.Process.Pid {
		t.Errorf("LiveDaemonPID gives pid %d, a sleep that is not a daemon. kill-server sends it SIGTERM", pid)
	}
}
