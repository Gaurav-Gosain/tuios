//go:build !windows

package tuie2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestASlowDaemonHoldsAnApproval stops a real daemon for 1.5 seconds while the
// hook for a PermissionRequest starts. With [agents.approvals] naming
// claude-code, the hook waits for the daemon, and the Inbox gets a request that
// it can answer. Without the table the hook gives up while the daemon is still
// stopped, so the harness asks in its pane at once.
//
// Negative control: with one limit of 500 ms for both, the hook gives up before
// the daemon runs again, and list-attention never shows a request_id.
func TestASlowDaemonHoldsAnApproval(t *testing.T) {
	requireReal(t, "stops a daemon with SIGSTOP")
	for _, tc := range []struct {
		name, config string
	}{
		{"approvals on", "[agents.approvals]\nenabled = [\"claude-code\"]\nhold_seconds = 60\n"},
		{"approvals off", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			killDaemon(t, base)
			dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(tc.config), 0o600); err != nil {
				t.Fatal(err)
			}
			mustCLI(t, base, "new", "e2e-agent", "--detach")
			pid := daemonPID(t, base)
			if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGCONT) })

			hook := exec.Command(tuiosBin, "agent-hook", "claude-code", "--session", "e2e-agent", "--window", "0", "--explain")
			hook.Dir = workDirIn(t, base)
			hook.Env = append(os.Environ(), "SHELL=/bin/sh")
			for _, key := range xdgKeys {
				hook.Env = append(hook.Env, key+"="+xdgDir(base, key))
			}
			hook.Stdin = strings.NewReader(permissionRequest)
			var stdout, stderr bytes.Buffer
			hook.Stdout, hook.Stderr = &stdout, &stderr
			if err := hook.Start(); err != nil {
				t.Fatal(err)
			}
			exited := make(chan struct{})
			go func() {
				_ = hook.Wait()
				close(exited)
			}()
			t.Cleanup(func() {
				_ = hook.Process.Kill()
				<-exited
			})

			if tc.config == "" {
				select {
				case <-exited:
				case <-time.After(4 * time.Second):
					t.Fatal("with approvals off, the hook waits for a stopped daemon")
				}
				if stdout.Len() != 0 || !strings.Contains(stderr.String(), "gave up after 500ms") {
					t.Fatalf("the hook printed %q and explained %s", stdout.String(), stderr.String())
				}
				return
			}
			pause(t, "keep the daemon stopped for longer than 500 ms", 1500*time.Millisecond)
			if err := syscall.Kill(pid, syscall.SIGCONT); err != nil {
				t.Fatal(err)
			}
			for end := time.Now().Add(uiTimeout); ; {
				items := mustCLI(t, base, "list-attention", "--json")
				if strings.Contains(items, "\"request_id\"") {
					break
				}
				if time.Now().After(end) {
					t.Fatalf("the Inbox never got a request to answer: %s", items)
				}
				pause(t, "poll list-attention for the held request", 50*time.Millisecond)
			}
			select {
			case <-exited:
				t.Fatalf("the hook ended before an answer: %q, %s", stdout.String(), stderr.String())
			default:
			}
		})
	}
}
