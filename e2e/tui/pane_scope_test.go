package tuie2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// TestPaneRunsInItsOwnScope: a daemon that runs as a systemd user service
// starts each pane in a transient scope of its own with OOMPolicy=continue,
// so the OOM killer taking a pane's process never stops the daemon's unit.
// The suite's daemon is no service, so the pane_scope knob turns the check
// of its cgroup off; the scope itself is made by the person's real user
// manager. The pane's shell reads its own cgroup, the manager reports the
// scope's OOMPolicy, and the scope is gone once the pane closes.
//
// It changes the real user manager, so it runs only on a machine or in a
// container kept for tests, which says so with TUIOS_E2E_OWN_USER_MANAGER=1,
// as TestDaemonRunsAsAService does. TestPaneWithoutAUserManagerStartsAsBefore
// runs everywhere.
//
// Negative control: see NEGATIVE_CONTROLS.md, "A pane's own scope".
func TestPaneRunsInItsOwnScope(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd scopes are on Linux")
	}
	requireReal(t, "the scope holds the daemon's own pane processes")
	ownUserManager(t)
	private := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "systemd", "private")
	for _, c := range []string{"bus", "private socket"} {
		t.Run(c, func(t *testing.T) {
			base := t.TempDir()
			killDaemon(t, base)
			t.Setenv(testknob.Env, testknob.Merge(os.Getenv(testknob.Env), "pane_scope=1"))
			if c == "private socket" {
				if _, err := os.Stat(private); err != nil {
					t.Skipf("no private socket of the user manager: %v", err)
				}
				dir := filepath.Join(xdgDir(base, "XDG_RUNTIME_DIR"), "systemd")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(private, filepath.Join(dir, "private")); err != nil {
					t.Fatal(err)
				}
				t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
			}
			paneScope(t, base)
		})
	}
}

func ownUserManager(t *testing.T) {
	t.Helper()
	if os.Getenv("TUIOS_E2E_OWN_USER_MANAGER") != "1" {
		t.Skip("changes the real systemd user manager; set TUIOS_E2E_OWN_USER_MANAGER=1 on a machine kept for tests")
	}
	if err := exec.Command("systemctl", "--user", "show", "-p", "Version").Run(); err != nil {
		t.Skipf("no systemd user manager: %v", err)
	}
}

const protoStarts = 50

// TestProtocolAgentRunsInThePaneScope starts protocol agents one after the
// other. Each agent is a script that writes its own cgroup and the cgroup of a
// child it starts at once. Both must be the scope of the agent's pane: tuios
// agent-proto waits for that scope before it starts the agent. Before that, the
// agent started first and stayed in the daemon's unit with all its children. On
// about half of the starts the scope lost that race, so the test starts many.
//
// It needs a user manager kept for tests, as TestPaneRunsInItsOwnScope does.
//
// Negative control: see NEGATIVE_CONTROLS.md, "A pane's own scope".
func TestProtocolAgentRunsInThePaneScope(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd scopes are on Linux")
	}
	requireReal(t, "the scope holds the daemon's own pane processes")
	ownUserManager(t)
	base := t.TempDir()
	killDaemon(t, base)
	t.Setenv(testknob.Env, testknob.Merge(os.Getenv(testknob.Env), "pane_scope=1"))
	const sess = "e2e-proto-scope"
	mustCLI(t, base, "new", sess, "--detach")
	var outside []string
	for i := range protoStarts {
		window, got := protocolAgentCgroups(t, base, sess, i)
		pid := panePIDs(t, base, sess)[window]
		want := fmt.Sprintf("tuios-pane-%d.scope", pid)
		for who, cgroup := range got {
			if filepath.Base(cgroup) != want {
				outside = append(outside, fmt.Sprintf("start %d: %s is in %s, want %s", i, []string{"the agent", "its child"}[who], cgroup, want))
			}
		}
		mustCLI(t, base, "close-window", "-s", sess, window)
	}
	if len(outside) > 0 {
		t.Fatalf("ASSERTION: %d of %d processes are not in the scope of their pane:\n%s", len(outside), 2*protoStarts, strings.Join(outside, "\n"))
	}
}

func protocolAgentCgroups(t *testing.T, base, sess string, n int) (string, []string) {
	t.Helper()
	out := filepath.Join(base, fmt.Sprintf("proto-%d", n))
	script := "{ cat /proc/$$/cgroup; sh -c 'cat /proc/$$/cgroup; :'; } > " + out + ".tmp; mv " + out + ".tmp " + out + "; exec sleep 600"
	window := newCommandWindow(t, base, sess, fmt.Sprintf("agent-%d", n), false,
		tuiosBin, "agent-proto", "--protocol", "acp", "--", "sh", "-c", script)
	deadline := time.Now().Add(uiTimeout)
	for {
		if raw, err := os.ReadFile(out); err == nil {
			lines := strings.Fields(string(raw))
			if len(lines) != 2 {
				t.Fatalf("the agent wrote %q, want two cgroups", raw)
			}
			return window, lines
		}
		if time.Now().After(deadline) {
			t.Fatalf("ASSERTION: the protocol agent %d never started", n)
		}
		pause(t, "poll again until the state it waits for shows", 20*time.Millisecond)
	}
}

// TestPaneWithoutAUserManagerStartsAsBefore is the fallback of
// TestPaneRunsInItsOwnScope, and it runs everywhere: with no user manager to
// ask, the pane starts as before, in the daemon's cgroup, and the daemon says
// once why. The daemon's runtime dir is the test's, with no systemd/private
// and no bus in it, and the bus address is cleared, so nothing reaches the
// real user manager. A protocol agent, which waits for its pane's scope when
// one is on its way, starts there too.
func TestPaneWithoutAUserManagerStartsAsBefore(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd scopes are on Linux")
	}
	requireReal(t, "reads the cgroup of the daemon's own pane process")
	base := t.TempDir()
	killDaemon(t, base)
	t.Setenv(testknob.Env, testknob.Merge(os.Getenv(testknob.Env), "pane_scope=1"))
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	const sess = "e2e-noscope"
	mustCLI(t, base, "new", sess, "--detach")
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", helloImage(t, base).PID))
	if err != nil {
		t.Fatal(err)
	}
	own := strings.TrimSpace(string(raw))
	out := filepath.Join(base, "cgroup.txt")
	deadline := time.Now().Add(uiTimeout)
	for {
		mustCLI(t, base, "send-text", "-s", sess, "cat /proc/$$/cgroup > "+out+".tmp && mv "+out+".tmp "+out+"\n")
		pause(t, "poll again until the state it waits for shows", 100*time.Millisecond)
		if raw, err := os.ReadFile(out); err == nil {
			if got := strings.TrimSpace(string(raw)); got != own {
				t.Fatalf("ASSERTION: the pane is in %s and its daemon in %s, with no user manager", got, own)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ASSERTION: the pane never ran its command")
		}
	}
	for {
		raw, _ := os.ReadFile(daemonLogOf(t, base))
		if strings.Contains(string(raw), "Panes stay in the daemon's unit") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ASSERTION: the daemon did not say why the panes have no scope:\n%s", raw)
		}
		pause(t, "poll again until the state it waits for shows", 50*time.Millisecond)
	}
	if _, cgroups := protocolAgentCgroups(t, base, sess, 0); cgroups[0] != own || cgroups[1] != own {
		t.Fatalf("ASSERTION: a protocol agent is in %v and its daemon in %s, with no user manager", cgroups, own)
	}
}

func paneScope(t *testing.T, base string) {
	const sess = "e2e-scope"
	mustCLI(t, base, "new", sess, "--detach")
	out := filepath.Join(base, "cgroup.txt")
	mustCLI(t, base, "send-text", "-s", sess, "cat /proc/$$/cgroup > "+out+".tmp && mv "+out+".tmp "+out+"\n")
	var scope string
	deadline := time.Now().Add(uiTimeout)
	for {
		raw, _ := os.ReadFile(out)
		line := strings.TrimSpace(string(raw))
		if unit := filepath.Base(line); strings.HasPrefix(unit, "tuios-pane-") && strings.HasSuffix(unit, ".scope") {
			scope = unit
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ASSERTION: the pane's shell is not in a scope of its own: %q", line)
		}
		pause(t, "poll again until the state it waits for shows", 50*time.Millisecond)
		mustCLI(t, base, "send-text", "-s", sess, "cat /proc/$$/cgroup > "+out+".tmp && mv "+out+".tmp "+out+"\n")
	}
	show := func() string {
		b, _ := exec.Command("systemctl", "--user", "show", "-p", "OOMPolicy", "-p", "LoadState", "-p", "ActiveState", scope).Output()
		return string(b)
	}
	if got := show(); !strings.Contains(got, "OOMPolicy=continue") || !strings.Contains(got, "ActiveState=active") {
		t.Fatalf("ASSERTION: the scope %s is not active with OOMPolicy=continue:\n%s", scope, got)
	}
	mustCLI(t, base, "kill-session", sess)
	deadline = time.Now().Add(uiTimeout)
	for !strings.Contains(show(), "LoadState=not-found") {
		if time.Now().After(deadline) {
			t.Fatalf("ASSERTION: the scope %s stayed after its pane closed:\n%s", scope, show())
		}
		pause(t, "poll again until the state it waits for shows", 100*time.Millisecond)
	}
}
