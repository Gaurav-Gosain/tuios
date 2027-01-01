package tuie2e

import (
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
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

type leftPane struct {
	window, scope string
	left          int
}

func (p leftPane) runs() bool {
	raw, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", p.left))
	_, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", p.left))
	return err == nil && strings.Contains(string(raw), p.scope)
}

func leavingPane(t *testing.T, base, sess, name, parent, program string) leftPane {
	t.Helper()
	out := filepath.Join(base, name)
	script := out + ".sh"
	body := "#!/bin/sh\nwhile ! grep -q tuios-pane- /proc/$$/cgroup; do sleep 0.05; done\n" +
		"setsid sh -c '" + strings.ReplaceAll(program, "'", "'\\''") + "' </dev/null >/dev/null 2>&1 &\n" +
		"{ cat /proc/$$/cgroup; echo $!; } >" + out + ".tmp; mv " + out + ".tmp " + out + "\nexec sleep 600\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	args := []string{"start-agent", script, "-s", sess, "--name", name, "--no-wait", "--print-id"}
	if parent != "" {
		args = append(args, "--parent", parent)
	}
	p := leftPane{window: strings.TrimSpace(mustCLI(t, base, args...))}
	for end := time.Now().Add(uiTimeout); ; pause(t, "poll again until the pane has written its scope", 50*time.Millisecond) {
		raw, _ := os.ReadFile(out)
		if f := strings.Fields(string(raw)); len(f) == 2 {
			p.scope = filepath.Base(f[0])
			p.left, _ = strconv.Atoi(f[1])
			t.Cleanup(func() { _ = exec.Command("systemctl", "--user", "stop", p.scope).Run() })
			return p
		}
		if time.Now().After(end) {
			t.Fatalf("ASSERTION: the pane %s never had a scope", name)
		}
	}
}

func leadPane(t *testing.T, base, sess string) string {
	t.Helper()
	mustCLI(t, base, "new", sess, "--detach")
	lead := strings.TrimSpace(mustCLI(t, base, "start-agent", "sleep 600", "-s", sess, "--name", "lead", "--no-wait", "--print-id"))
	mustCLI(t, base, "set-agent-state", "-s", sess, "-w", lead, "working", "--harness", "claude-code")
	return lead
}

func leftReason(list, scope string) string {
	_, entry, _ := strings.Cut(list, scope+":")
	_, entry, _ = strings.Cut(entry, "Why tuios left them: ")
	why, _, _ := strings.Cut(entry, "\n")
	return why
}

// TestAClosedAgentPaneLeavesNoIdlePrograms closes panes that left a program
// in a session of its own. Two must end: an idle program, and a tuios daemon
// that has no sessions, both left by an agent that an agent started. All else
// stays, with its reason in the log and in "doctor closed-panes": what a
// person's pane left, a server on a Unix socket or on a TCP port that nobody is
// connected to, a client of a program outside the pane, a tuios daemon with a
// session, and a job that wakes for a moment every three seconds. A pane that is
// open keeps its program. The watch is 6 seconds here and not 10 minutes.
//
// It needs a user manager kept for tests, as TestPaneRunsInItsOwnScope does.
//
// Negative control: see NEGATIVE_CONTROLS.md, "A pane's own scope".
func TestAClosedAgentPaneLeavesNoIdlePrograms(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd scopes are on Linux")
	}
	requireReal(t, "the scope holds the daemon's own pane processes")
	ownUserManager(t)
	base := t.TempDir()
	killDaemon(t, base)
	t.Setenv(testknob.Env, testknob.Merge(os.Getenv(testknob.Env), "pane_scope=1", "rest_watch_ms=6000"))
	const sess = "e2e-rest"
	lead := leadPane(t, base, sess)

	served, outside := filepath.Join(base, "served"), filepath.Join(base, "outside")
	unixOutside, err := net.Listen("unix", outside)
	if err != nil {
		t.Fatal(err)
	}
	defer unixOutside.Close()
	tcpOutside, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpOutside.Close()
	daemon := func(name string) (string, string) {
		own := filepath.Join(base, name+".d")
		if err := os.MkdirAll(own, 0o700); err != nil {
			t.Fatal(err)
		}
		killDaemon(t, own)
		line := "exec env -u " + testknob.Env + " -u TUIOS_SOCKET -u TUIOS_PANE_ID -u TUIOS_PANE_TOKEN -u TUIOS_SESSION"
		for _, key := range xdgKeys {
			line += " " + key + "=" + xdgDir(own, key)
		}
		return own, line + " " + tuiosBin + " daemon"
	}
	bareBase, bareDaemon := daemon("bare")
	usedBase, usedDaemon := daemon("used")

	idle := leavingPane(t, base, sess, "idle", lead, "exec sleep 600")
	open := leavingPane(t, base, sess, "open", lead, "exec sleep 600")
	bare := leavingPane(t, base, sess, "baredaemon", lead, bareDaemon)
	person := leavingPane(t, base, sess, "person", "", "exec sleep 600")
	kept := map[string]leftPane{
		"listens on the socket " + served: leavingPane(t, base, sess, "server", lead,
			"exec perl -MIO::Socket::UNIX -e '$l=IO::Socket::UNIX->new(Local=>\""+served+"\",Listen=>5); $l->accept'"),
		"listens on TCP port": leavingPane(t, base, sess, "web", lead,
			"exec perl -MIO::Socket::INET -e '$l=IO::Socket::INET->new(LocalAddr=>\"127.0.0.1\",Listen=>5); $l->accept'"),
		"has an open network connection": leavingPane(t, base, sess, "waits", lead,
			"exec perl -MIO::Socket::INET -e '$c=IO::Socket::INET->new(\""+tcpOutside.Addr().String()+"\"); <$c>'"),
		"is connected to a program outside the pane": leavingPane(t, base, sess, "client", lead,
			"exec perl -MIO::Socket::UNIX -e '$c=IO::Socket::UNIX->new(Peer=>\""+outside+"\"); <$c>'"),
		"a tuios daemon among them has sessions": leavingPane(t, base, sess, "useddaemon", lead, usedDaemon),
		"one of them still works": leavingPane(t, base, sess, "job", lead,
			"exec perl -e 'while(1){select undef,undef,undef,3}'"),
	}
	waitUntil(t, "both daemons answer", uiTimeout, func() (bool, string) {
		a, errA := tuiosCLI(t, bareBase, "call", "list-sessions")
		b, errB := tuiosCLI(t, usedBase, "call", "list-sessions")
		return errA == nil && errB == nil, a + b
	})
	mustCLI(t, usedBase, "new", "inner", "--detach")
	waitUntil(t, "the server listens and both clients are connected", uiTimeout, func() (bool, string) {
		_, err := os.Stat(served)
		return err == nil, fmt.Sprint(err)
	})
	for _, l := range []net.Listener{unixOutside, tcpOutside} {
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}

	for _, p := range append(slices.Collect(maps.Values(kept)), person, idle, bare) {
		mustCLI(t, base, "close-window", "-s", sess, p.window)
	}
	for what, p := range map[string]leftPane{"(sleep)": idle, "(tuios)": bare} {
		waitUntil(t, "the daemon stops "+what, 2*uiTimeout, func() (bool, string) {
			raw, _ := os.ReadFile(daemonLogOf(t, base))
			return !p.runs() && strings.Contains(string(raw), "Stopped 1 programs that a closed pane left in "+p.scope+" "+what), string(raw)
		})
	}
	for why, p := range kept {
		waitUntil(t, "the log says why it leaves a program: "+why, 2*uiTimeout, func() (bool, string) {
			raw, _ := os.ReadFile(daemonLogOf(t, base))
			for line := range strings.Lines(string(raw)) {
				if strings.Contains(line, p.scope) {
					return strings.Contains(line, "tuios leaves them: ") && strings.Contains(line, why), line
				}
			}
			return false, string(raw)
		})
	}
	kept["no agent opened the pane for another agent"] = person
	list := mustCLI(t, base, "doctor", "closed-panes")
	for what, p := range kept {
		if !p.runs() {
			t.Errorf("ASSERTION: this has ended: %s", what)
		}
		if why := leftReason(list, p.scope); !strings.Contains(why, what) {
			t.Errorf("ASSERTION: doctor closed-panes gives %q for %s, want %q:\n%s", why, p.scope, what, list)
		}
	}
	if !open.runs() {
		t.Error("ASSERTION: the program of an open pane has ended")
	}
	for _, p := range []leftPane{idle, bare, open} {
		if strings.Contains(list, p.scope) {
			t.Errorf("ASSERTION: doctor closed-panes lists %s, which left nothing:\n%s", p.scope, list)
		}
	}
}

// TestAnAgentPaneHasAMemoryLimit gives the panes that an agent opens a limit of
// 96 MB, upgrades the daemon, and lets a program in one of them take 300 MB.
// The system must end that program only. The pane and the log say so. A pane of
// the person has no limit, and the same program runs on in it.
//
// It needs a user manager kept for tests, as TestPaneRunsInItsOwnScope does.
//
// Negative control: see NEGATIVE_CONTROLS.md, "A pane's own scope".
func TestAnAgentPaneHasAMemoryLimit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd scopes are on Linux")
	}
	requireReal(t, "the scope holds the daemon's own pane processes")
	ownUserManager(t)
	base := t.TempDir()
	t.Setenv(testknob.Env, testknob.Merge(os.Getenv(testknob.Env), "pane_scope=1"))
	writeConfig(t, base, "[daemon]\nagent_memory_mb = 96\n")
	startHandoffDaemon(t, base, "pane_scope=1")
	const sess = "e2e-limit"
	lead := leadPane(t, base, sess)

	start := filepath.Join(base, "start")
	take := "while ! [ -e " + start + " ]; do sleep 0.1; done; exec perl -e '$x=\"x\" x 300_000_000; substr($x,$_*4096,1)=\"y\" for 0..70000; sleep 600'"
	child := leavingPane(t, base, sess, "child", lead, take)
	person := leavingPane(t, base, sess, "person", "", take)
	limitOf := func(p leftPane, file string) string {
		raw, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", p.left))
		dir := strings.TrimPrefix(strings.TrimSpace(string(raw)), "0::")
		raw, _ = os.ReadFile(filepath.Join("/sys/fs/cgroup", dir, file))
		return strings.TrimSpace(string(raw))
	}
	waitUntil(t, "the pane of the agent has its limit", uiTimeout, func() (bool, string) {
		ram, swap := limitOf(child, "memory.max"), limitOf(child, "memory.swap.max")
		return ram == "100663296" && swap == "25165824", ram + " " + swap
	})
	if ram := limitOf(person, "memory.max"); ram != "max" {
		t.Fatalf("ASSERTION: a pane of the person has a limit of %s", ram)
	}
	if _, out, err := daemonUpgrade(t, base, copyTuios(t)); err != nil {
		t.Fatalf("daemon upgrade: %v\n%s", err, out)
	}
	if err := os.WriteFile(start, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the system ends the program", uiTimeout, func() (bool, string) { return !child.runs(), "" })
	waitUntil(t, "the pane says why", uiTimeout, func() (bool, string) {
		screen, _ := tuiosCLI(t, base, "capture-pane", "-s", sess, "-w", child.window)
		return strings.Contains(strings.Join(strings.Fields(screen), " "), "this pane reached its memory limit of 96 MB"), screen
	})
	waitUntil(t, "the log says why", uiTimeout, func() (bool, string) {
		raw, _ := os.ReadFile(daemonLogOf(t, base))
		return strings.Contains(string(raw), "reached its memory limit of 96 MB"), string(raw)
	})
	if !person.runs() {
		t.Error("ASSERTION: the program in the pane of the person ended")
	}
	if raw, _ := exec.Command("systemctl", "--user", "is-active", child.scope).Output(); strings.TrimSpace(string(raw)) != "active" {
		t.Errorf("ASSERTION: the pane ended with the program: %s", raw)
	}
}

// TestStopLeftoversOffLeavesEveryProgram: with daemon.stop_leftovers off, an
// idle program stays, and the daemon takes the change from a running set-config.
// On again, the same program in a new pane ends.
//
// Negative control: see NEGATIVE_CONTROLS.md, "A pane's own scope".
func TestStopLeftoversOffLeavesEveryProgram(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd scopes are on Linux")
	}
	requireReal(t, "the scope holds the daemon's own pane processes")
	ownUserManager(t)
	base := t.TempDir()
	killDaemon(t, base)
	t.Setenv(testknob.Env, testknob.Merge(os.Getenv(testknob.Env), "pane_scope=1", "rest_watch_ms=2000"))
	writeConfig(t, base, "[daemon]\nstop_leftovers = false\n")
	const sess = "e2e-rest-off"
	lead := leadPane(t, base, sess)
	off := leavingPane(t, base, sess, "off", lead, "exec sleep 600")
	mustCLI(t, base, "close-window", "-s", sess, off.window)
	writeConfig(t, base, "[daemon]\nstop_leftovers = true\n")
	mustCLI(t, base, "config", "apply")
	on := leavingPane(t, base, sess, "on", lead, "exec sleep 600")
	mustCLI(t, base, "close-window", "-s", sess, on.window)
	waitUntil(t, "the idle program ends with the option on", 2*uiTimeout, func() (bool, string) {
		raw, _ := os.ReadFile(daemonLogOf(t, base))
		return !on.runs(), string(raw)
	})
	if !off.runs() {
		t.Error("ASSERTION: the program ended with daemon.stop_leftovers off")
	}
	if why := leftReason(mustCLI(t, base, "doctor", "closed-panes"), off.scope); why != "daemon.stop_leftovers is off" {
		t.Errorf("ASSERTION: doctor closed-panes gives the reason %q", why)
	}
}

// TestAnUpgradeEndsTheWatchOfAClosedPane closes an agent's pane with an idle
// program and upgrades the daemon while it watches. The program must stay, and
// "doctor closed-panes" must say that the watch was lost.
//
// It needs a user manager kept for tests, as TestPaneRunsInItsOwnScope does.
//
// Negative control: see NEGATIVE_CONTROLS.md, "A pane's own scope".
func TestAnUpgradeEndsTheWatchOfAClosedPane(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd scopes are on Linux")
	}
	requireReal(t, "the scope holds the daemon's own pane processes")
	ownUserManager(t)
	base := t.TempDir()
	t.Setenv(testknob.Env, testknob.Merge(os.Getenv(testknob.Env), "pane_scope=1", "rest_watch_ms=8000"))
	startHandoffDaemon(t, base, "pane_scope=1", "rest_watch_ms=8000")
	const sess = "e2e-rest-upgrade"
	p := leavingPane(t, base, sess, "idle", leadPane(t, base, sess), "exec sleep 600")
	reason := func(want string) {
		t.Helper()
		waitUntil(t, "doctor closed-panes says: "+want, 2*uiTimeout, func() (bool, string) {
			list := mustCLI(t, base, "doctor", "closed-panes")
			return strings.Contains(leftReason(list, p.scope), want), list
		})
	}
	mustCLI(t, base, "close-window", "-s", sess, p.window)
	reason("tuios watches them until ")
	if _, out, err := daemonUpgrade(t, base, copyTuios(t)); err != nil {
		t.Fatalf("daemon upgrade: %v\n%s", err, out)
	}
	reason("tuios restarted or had an upgrade while it watched them")
	if !p.runs() {
		t.Error("ASSERTION: the program ended after an upgrade during the watch")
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
