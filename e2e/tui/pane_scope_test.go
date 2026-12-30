package tuie2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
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
		want := fmt.Sprintf("-%d.scope", pid)
		for who, cgroup := range got {
			if unit := filepath.Base(cgroup); !strings.HasPrefix(unit, "tuios-pane-") || !strings.HasSuffix(unit, want) {
				outside = append(outside, fmt.Sprintf("start %d: %s is in %s, want tuios-pane-*%s", i, []string{"the agent", "its child"}[who], cgroup, want))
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

// TestOOMKillerTakesAPaneBeforeTheDaemon reads the oom_score_adj of a daemon,
// of a pane's first process and its child, of a background program whose parent
// has ended, and of a hook. The daemon's is as low as the kernel lets it go, and
// the others are higher. Then the test gives the pane the daemon's score, as a
// daemon of an older tuios did, and upgrades the daemon: the panes that run must
// have the higher score again.
//
// Negative control: see NEGATIVE_CONTROLS.md, "The OOM score of the daemon".
func TestOOMKillerTakesAPaneBeforeTheDaemon(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("oom_score_adj is on Linux")
	}
	requireReal(t, "reads the OOM score of the daemon and of its panes")
	base := t.TempDir()
	hook := filepath.Join(base, "hook-score")
	writeConfig(t, base, "[hooks]\nafter-new-window = \"cat /proc/self/oom_score_adj > "+hook+".tmp && mv "+hook+".tmp "+hook+"\"\n")
	startHandoffDaemon(t, base)
	const sess = "e2e-oom"
	window := newCommandWindow(t, base, sess, "a", false, "sh", "-c", "(sleep 600 & echo $! > "+filepath.Join(base, "orphan")+"); sleep 600 & wait")
	daemon := helloImage(t, base).PID
	shell := panePIDs(t, base, sess)[window]
	if shell == 0 {
		t.Fatalf("the pane has no pid: %v", panePIDs(t, base, sess))
	}
	var child, orphan int
	waitUntil(t, "the pane's programs run", uiTimeout, func() (bool, string) {
		raw, _ := os.ReadFile(filepath.Join(base, "orphan"))
		kids, _ := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", shell, shell))
		orphan, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
		child, _ = strconv.Atoi(strings.TrimSpace(string(kids)))
		comm, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", child))
		started := strings.HasSuffix(string(raw), "\n") && orphan > 0 && string(comm) == "sleep\n"
		return started, fmt.Sprintf("background program %q, children of the shell %q, the child runs %q", raw, kids, comm)
	})
	deadline := time.Now().Add(uiTimeout)
	for {
		if _, err := os.Stat(hook); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the hook never ran")
		}
		pause(t, "poll again until the state it waits for shows", 50*time.Millisecond)
	}

	own := oomScore(t, daemon)
	if own > 0 {
		if err := setOOMScore(daemon, own-1); err == nil {
			t.Fatalf("ASSERTION: the daemon's score is %d, and the kernel lets it go lower", own)
		}
	}
	raw, err := os.ReadFile(hook)
	if err != nil {
		t.Fatal(err)
	}
	inHook, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	above := func(when string, scores map[string]int) {
		t.Helper()
		t.Logf("%s: daemon %d, %v", when, own, scores)
		for name, score := range scores {
			if score <= own {
				t.Errorf("ASSERTION: %s: the score of %s is %d, not above the daemon's %d", when, name, score, own)
			}
		}
	}
	above("at the start", map[string]int{"the shell": oomScore(t, shell), "its child": oomScore(t, child), "a background program": oomScore(t, orphan), "a hook": inHook})

	for _, pid := range []int{shell, child, orphan} {
		if err := setOOMScore(pid, own); err != nil {
			t.Fatalf("give %d the daemon's score: %v", pid, err)
		}
	}
	if _, out, err := daemonUpgrade(t, base, copyTuios(t)); err != nil {
		t.Fatalf("daemon upgrade: %v\n%s", err, out)
	}
	if pid := helloImage(t, base).PID; pid != daemon {
		t.Fatalf("the daemon's pid changed from %d to %d", daemon, pid)
	}
	if after := oomScore(t, daemon); after != own {
		t.Errorf("ASSERTION: the daemon's score changed from %d to %d in the upgrade", own, after)
	}
	waitUntil(t, "the background program has the higher score", uiTimeout, func() (bool, string) {
		got := oomScore(t, orphan)
		return got > own, fmt.Sprintf("the program has %d, the daemon has %d", got, own)
	})
	above("after the upgrade", map[string]int{"the shell": oomScore(t, shell), "its child": oomScore(t, child)})
}

func oomScore(t *testing.T, pid int) int {
	t.Helper()
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/oom_score_adj", pid))
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func setOOMScore(pid, score int) error {
	return os.WriteFile(fmt.Sprintf("/proc/%d/oom_score_adj", pid), []byte(strconv.Itoa(score)), 0)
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
