package tuie2e

import (
	"errors"
	"net"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStopDaemonWithFullQueue(t *testing.T) {
	requireReal(t, "stops a daemon with SIGSTOP")
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"kill", []string{"kill-server"}},
		{"restart", []string{"restart-server", "--yes"}},
		{"upgrade", []string{"daemon", "upgrade", "--or-restart", "--binary", tuiosBin}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			killDaemon(t, base)
			if out, err := tuiosCLI(t, base, "start-server"); err != nil {
				t.Fatalf("start: %v: %s", err, out)
			}
			pid := daemonPID(t, base)
			if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if processAlive(pid) {
					_ = syscall.Kill(pid, syscall.SIGCONT)
				}
			}()
			path := filepath.Join(xdgDir(base, "XDG_RUNTIME_DIR"), "tuios", "tuios.sock")
			deadline := time.Now().Add(5 * time.Second)
			for {
				conn, err := net.DialTimeout("unix", path, time.Second)
				if errors.Is(err, syscall.EAGAIN) {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				_ = conn.Close()
				if time.Now().After(deadline) {
					t.Fatal("could not fill the listen queue")
				}
			}
			if tc.name == "restart" {
				plan, _ := tuiosCLI(t, base, "restart-server", "--dry-run")
				if !strings.Contains(plan, "tuios cannot say what a restart stops") {
					t.Fatalf("the preview claims to know what stops: %s", plan)
				}
			}
			out, err := tuiosCLI(t, base, tc.args...)
			if err != nil || processAlive(pid) {
				t.Fatalf("stop PID %d: %v: %s", pid, err, out)
			}
			if tc.name != "kill" && daemonPID(t, base) == pid {
				t.Fatal("daemon did not restart")
			}
		})
	}
}
