package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type listedHold struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	Number    uint64 `json:"number"`
	ExpiresAt int64  `json:"expires_at"`
	WaitsFor  string `json:"waits_for"`
}

func checkoutIn(t *testing.T, base, name string) string {
	t.Helper()
	dir := filepath.Join(base, name)
	for _, sub := range []string{".git/refs", ".git/objects", "src"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func thingHolds(t *testing.T, base string) []listedHold {
	t.Helper()
	out, _ := tuiosCLI(t, base, "hold", "ls", "--json")
	var res struct {
		Holds []listedHold `json:"holds"`
	}
	_ = json.Unmarshal([]byte(out), &res)
	return res.Holds
}

func waitHold(t *testing.T, base, why string, want func([]listedHold) bool) []listedHold {
	t.Helper()
	var got []listedHold
	waitUntil(t, why, 45*time.Second, func() (bool, string) {
		got = thingHolds(t, base)
		return want(got), fmt.Sprintf("%+v", got)
	})
	return got
}

func oneHolder(waiting int) func([]listedHold) bool {
	return func(h []listedHold) bool { return len(h) == 1+waiting && h[waiting].WaitsFor != "" == (waiting > 0) }
}

func noHolder(h []listedHold) bool { return len(h) == 0 }

func untilFile(started, end string) string {
	return "echo $TUIOS_HOLD > " + posixQuote(started) + ".tmp; pwd > " + posixQuote(started) + ".pwd; mv " + posixQuote(started) + ".tmp " + posixQuote(started) +
		"; until [ -e " + posixQuote(end) + " ]; do sleep 0.1; done"
}

func makeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func startHoldRun(t *testing.T, base string, env []string, name string, args ...string) (*exec.Cmd, string) {
	t.Helper()
	out := filepath.Join(base, name+".out")
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cmd := exec.Command(tuiosBin, append([]string{"hold", "run"}, args...)...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = workDirIn(t, base), append(cliEnv(base), env...), f, f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	})
	return cmd, out
}

// TestHoldRunGivesACheckoutToOneAgentAtATime: an agent runs a command under a
// hold on a checkout. A second agent that wants a folder in it waits, and its
// command runs only after the first one ended. While it waits, list-agents and
// the agents view say who holds the checkout and who waits. The exit status is
// that of the command. A hold ends when its pane closes, and when its process
// was stopped for longer than the ttl, which is what a machine that slept
// looks like. The process that comes back says so.
//
// How it could pass wrongly: the second command could be slow to start, so its
// place in the line is read before the first ends. The agents view could mark
// every row, so a third agent must have no mark.
//
// Negative controls: with thingOverlap comparing names for equality, the second
// command runs at once. With keep not looking at its own silence, the stopped
// process renews without a word when it comes back, and is told by the home.
func TestHoldRunGivesACheckoutToOneAgentAtATime(t *testing.T) {
	requireReal(t, "stops a process with SIGSTOP")
	base := t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	const sess = "e2e-hold-run"
	mustCLI(t, base, "new", sess, "--detach")
	waitForSessionInfo(t, base, sess)
	repo := checkoutIn(t, base, "app")
	pane := func(name, state string) string {
		id := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", sess, name, "--no-focus", "--print-id"))
		mustCLI(t, base, "set-agent-state", state, "-s", sess, "-w", id, "--harness", "claude-code", "-m", "Edit main.go")
		return id
	}
	one, two := pane("rebaser", "working"), pane("installer", "working")
	pane("bystander", "working")
	started, end, second := filepath.Join(base, "started"), filepath.Join(base, "end"), filepath.Join(base, "second")

	first := paneRun(t, base, sess, one, "first", tuiosBin+" hold run checkout:"+repo+" --reason 'rebase on main' -- sh -c "+posixQuote(untilFile(started, end)+"; exit 7"))
	waitForFileText(t, started, func(s string) bool { return strings.HasPrefix(s, "/") }, "the first command never ran under its hold")
	other := paneRun(t, base, sess, two, "other", "cd "+repo+"/src; "+tuiosBin+" hold run checkout:. --reason 'install on the phone' -- touch "+second)
	waitHold(t, base, "the second agent waits in line", oneHolder(1))

	listed := mustCLI(t, base, "list-agents", "-s", sess, "--all")
	if !containsAll(listed, "checkout:"+repo, "pane rebaser", "rebase on main", "with its command", "pane installer", "in line behind pane rebaser", "install on the phone") {
		t.Errorf("ASSERTION: list-agents does not say who holds and who waits:\n%s", listed)
	}

	term := startIn(t, base, startOpts{args: []string{"attach", sess}, cols: 200, rows: 50, shippedLooks: true})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) >= 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	says := func(s tuitest.Screen, name, words string) bool {
		r := fleetRowWith(s, name)
		return r >= 0 && (strings.Contains(s.Line(r), words) || strings.Contains(s.Line(r+1), words))
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return says(s, "rebaser", "holds app") && says(s, "installer", "waits for app")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the agents view does not say who holds and who waits: %v\n%s", err, term.Snapshot())
	}
	if s := term.Screen(); says(s, "bystander", "holds") || says(s, "bystander", "waits") {
		t.Errorf("ASSERTION: an agent with no hold is marked\n%s", term.Snapshot())
	}
	saveCockpitFrames(t, term, "cockpit-holds")

	if _, err := os.Stat(second); err == nil {
		t.Fatal("ASSERTION: the second command ran while the first held the checkout")
	}
	makeFile(t, end)
	if got := paneResult(t, first, "the first hold run never ended"); !strings.Contains(got, "EXIT=7") {
		t.Errorf("ASSERTION: hold run did not end with the status of its command:\n%s", got)
	}
	if got := paneResult(t, other, "the second hold run never ended"); !containsAll(got, "EXIT=0", "Waiting. checkout:"+repo+" is held by pane rebaser", "Reason: rebase on main.") {
		t.Errorf("ASSERTION: the second hold run did not wait and then run:\n%s", got)
	}
	if _, err := os.Stat(second); err != nil {
		t.Error("ASSERTION: the second command never ran")
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !says(s, "rebaser", "holds app") && !says(s, "installer", "waits for app") && !says(s, "installer", "holds app")
	}, uiTimeout); err != nil {
		t.Errorf("ASSERTION: the agents view still shows a hold that ended: %v\n%s", err, term.Snapshot())
	}

	paneRun(t, base, sess, one, "closed", tuiosBin+" hold run checkout:"+repo+" --reason 'pane that closes' -- sleep 600")
	waitHold(t, base, "the pane that closes holds the checkout", oneHolder(0))
	mustCLI(t, base, "close-window", "-s", sess, one)
	waitHold(t, base, "the hold ends with its pane", noHolder)

	cmd, said := startHoldRun(t, base, nil, "slept", "checkout:"+repo, "--reason", "asleep", "--ttl", "10s", "--", "sh", "-c", "sleep 25")
	waitHold(t, base, "the process that sleeps holds the checkout", oneHolder(0))
	if err := cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	waitHold(t, base, "the hold of the stopped process ends", noHolder)
	if err := cmd.Process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	waitForFileText(t, said, func(s string) bool { return containsAll(s, "ended before its command", "was asleep") }, "the process that came back never said its hold ended")
	alive(t, term, "after the holds")
}

// TestHoldRunOverALink: two agents on one machine want a checkout on a linked
// one. The first runs its command there, in the checkout. The second waits in
// line there. A copy into the held checkout is refused, and a copy under the
// hold goes in. After the first ends, the second gets the hold. A move to the
// linked machine takes a file out of a checkout that is held here.
//
// Negative control: with cs.linkPane not in holdCaller, the two agents are one
// holder and no name tells them apart. With heldAgainst empty, the refused copy
// goes in. With src_hold cut from tuios cp, its own hold refuses the move.
func TestHoldRunOverALink(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base, remote := t.TempDir(), remoteMachine(t)
	killDaemon(t, base)
	startLinkedPair(t, base, remote, "work")
	conf, err := os.ReadFile(filepath.Join(xdgDir(remote, "XDG_CONFIG_HOME"), "tuios", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	applyRemoteConfig(t, remote, string(conf)+"\n[hosts.\"*\"]\nfiles_roots = [\"~\", \""+remote+"\"]\n")
	repo := checkoutIn(t, remote, "app")
	pane := func(name string) string {
		return strings.TrimSpace(mustCLI(t, base, "new-window", "-s", "home", name, "--no-focus", "--print-id"))
	}
	one, two, three := pane("one"), pane("two"), pane("three")
	started, end := filepath.Join(remote, "started"), filepath.Join(remote, "end")
	run := tuiosBin + " hold run --on build checkout:" + repo

	first := paneRun(t, base, "home", one, "first", run+" --reason rebase -- sh -c "+posixQuote(untilFile(started, end)+"; echo far-done; exit 3"))
	pass := strings.TrimSpace(waitForFileText(t, started, func(s string) bool { return strings.HasPrefix(s, "/") }, "the first command never ran on the other machine"))
	if cwd, _ := os.ReadFile(started + ".pwd"); strings.TrimSpace(string(cwd)) != repo {
		t.Errorf("ASSERTION: the command ran in %q, want the held checkout %s", cwd, repo)
	}
	file := filepath.Join(base, "new.txt")
	if err := os.WriteFile(file, []byte("from the second agent\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	second := paneRun(t, base, "home", two, "second", run+" --here --reason install -- "+tuiosBin+" cp "+file+" build:"+repo+"/under-hold.txt")
	holds := waitHold(t, remote, "the second agent waits in line on the other machine", oneHolder(1))
	if holds[0].Label == holds[1].Label || !strings.Contains(holds[0].Label, " on ") {
		t.Errorf("ASSERTION: the two agents have one name: %+v", holds)
	}
	out, code := cliInPane(t, base, "home", three, "refused", "cp", file, "build:"+repo+"/refused.txt")
	if code == 0 || !containsAll(out, "is held by "+holds[0].Label+". It was taken ", "Reason: rebase.", "ask the holder") {
		t.Errorf("ASSERTION: a copy into a held checkout went in, or does not say why not: exit %d\n%s", code, out)
	}
	if left, _ := filepath.Glob(filepath.Join(repo, "*")); len(left) != 2 {
		t.Errorf("ASSERTION: the refused copy left files in the checkout: %v", left)
	}
	if out, code := cliInPane(t, base, "home", three, "free", "cp", file, "build:"+filepath.Join(remote, "free.txt")); code != 0 {
		t.Errorf("ASSERTION: a copy beside the held checkout was refused: exit %d\n%s", code, out)
	}
	if len(pass) < 8 {
		t.Errorf("ASSERTION: the command does not know its hold: %q", pass)
	}

	makeFile(t, end)
	if got := paneResult(t, first, "the first hold run never ended"); !containsAll(got, "far-done", "EXIT=3") {
		t.Errorf("ASSERTION: the command on the other machine lost its output or status:\n%s", got)
	}
	if got := paneResult(t, second, "the copy under the hold never ended"); !containsAll(got, "Waiting. checkout:"+repo+" is held by ", "EXIT=0") {
		t.Errorf("ASSERTION: the copy under the hold did not wait and then go in:\n%s", got)
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "under-hold.txt")); string(got) != "from the second agent\n" {
		t.Errorf("ASSERTION: the copy under the hold is not in the checkout: %q", got)
	}
	waitHold(t, remote, "no hold is left", noHolder)

	mine := checkoutIn(t, base, "mine")
	src := filepath.Join(mine, "a.txt")
	makeFile(t, src)
	moved := filepath.Join(remote, "moved.txt")
	out, code = cliInPane(t, base, "home", three, "move", "hold", "run", "checkout:"+mine, "--reason", "send", "--", tuiosBin, "cp", "--move", src, "build:"+moved)
	if _, err := os.Stat(moved); code != 0 || err != nil {
		t.Errorf("ASSERTION: a move out of a held checkout did not work under its hold: exit %d, %v\n%s", code, err, out)
	}
	if _, err := os.Stat(src); err == nil {
		t.Error("ASSERTION: the move left its source")
	}
}

// TestAHoldOutlivesAShortLossAndEndsInALongOne: a command here holds a
// checkout on a linked machine. The hold keeps its number when the link is
// away for less than the ttl, when the daemon there starts again, and when the
// daemon here starts again. When the link is away for longer, the hold ends
// there, the next caller gets it with a higher number, and the command that
// still runs here is told.
//
// How it could pass wrongly: the link could come back before anybody noticed
// that it was away, so the test waits until a renewal is late, and then for a
// renewal after the link is back.
//
// Negative controls: with restoreThing empty, the hold is gone after the daemon
// there starts again. With the renewal cut from run, the hold ends in the short loss.
func TestAHoldOutlivesAShortLossAndEndsInALongOne(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base, remote := t.TempDir(), remoteMachine(t)
	killDaemon(t, base)
	startLinkedPair(t, base, remote, "work")
	repo := checkoutIn(t, remote, "app")
	cut := filepath.Join(base, "cut")
	ssh := filepath.Join(base, "fake-ssh-remote")
	script, err := os.ReadFile(ssh)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(script), "#!/bin/sh\n", "#!/bin/sh\n[ -e "+posixQuote(cut)+" ] && exit 255\n", 1)
	if err := os.WriteFile(ssh, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"TUIOS_SSH=" + ssh}
	loseLink := func() {
		makeFile(t, cut)
		breakTheLink(t)
	}

	const ttl = 24 * time.Second
	end := filepath.Join(base, "end")
	cmd, said := startHoldRun(t, base, env, "holder", "--on", "build", "--here", "checkout:"+repo, "--reason", "copy", "--ttl", ttl.String(),
		"--", "sh", "-c", untilFile(filepath.Join(base, "started"), end)+"; exit 5")
	was := waitHold(t, remote, "the hold is taken over the link", oneHolder(0))[0]
	renewed := func(why string) {
		t.Helper()
		since := time.Now().Add(ttl).UnixNano()
		got := waitHold(t, remote, "the hold is renewed "+why, func(h []listedHold) bool { return len(h) == 1 && h[0].ExpiresAt > since })
		if got[0].Number != was.Number {
			t.Fatalf("ASSERTION: %s the hold went from number %d to %d", why, was.Number, got[0].Number)
		}
	}

	loseLink()
	waitUntil(t, "a renewal is late", ttl, func() (bool, string) {
		h := thingHolds(t, remote)
		left := time.Duration(0)
		if len(h) == 1 {
			left = time.Until(time.Unix(0, h[0].ExpiresAt))
		}
		return len(h) == 1 && left < ttl*5/8, left.String()
	})
	if err := os.Remove(cut); err != nil {
		t.Fatal(err)
	}
	renewed("after a short loss of the link")

	mustCLI(t, remote, "kill-server")
	mustCLI(t, remote, "start-server")
	renewed("after the daemon there started again")

	mustCLI(t, base, "kill-server")
	if out, err := tuiosCLIEnv(t, base, env, "start-server"); err != nil {
		t.Fatalf("start the daemon here: %v\n%s", err, out)
	}
	renewed("after the daemon here started again")
	if got, _ := os.ReadFile(said); strings.Contains(string(got), "ended") {
		t.Fatalf("ASSERTION: the holder was told that its hold ended:\n%s", got)
	}

	next, nextSaid := startHoldRun(t, remote, nil, "next", "checkout:"+repo, "--reason", "next", "--", "sh", "-c", untilFile(filepath.Join(remote, "next"), end))
	waitHold(t, remote, "the next caller waits", oneHolder(1))
	loseLink()
	got := waitHold(t, remote, "the next caller gets the hold after the long loss", func(h []listedHold) bool {
		return len(h) == 1 && h[0].Number > was.Number
	})
	waitForFileText(t, said, func(s string) bool {
		return containsAll(s, "ended before its command", "Another agent can change the same thing now")
	}, "the holder was never told that its hold ended")
	makeFile(t, end)
	if err := cmd.Wait(); cmd.ProcessState.ExitCode() != 5 {
		all, _ := os.ReadFile(said)
		t.Errorf("ASSERTION: the command of the lost hold ended with %v, want its own status 5\n%s", err, all)
	}
	if err := next.Wait(); err != nil {
		all, _ := os.ReadFile(nextSaid)
		t.Errorf("ASSERTION: the next caller, with number %d, failed: %v\n%s", got[0].Number, err, all)
	}
}

func TestDowngradeWithActiveThingHold(t *testing.T) {
	old := os.Getenv("TUIOS_E2E_OLD_BIN")
	if old == "" {
		t.Skip("Set TUIOS_E2E_OLD_BIN to a build without hold-thing.")
	}
	requireReal(t, "live upgrade runs another binary")
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLIBinEnv(t, old, base, nil, "start-server"); err != nil {
		t.Fatalf("start: %v %s", err, out)
	}
	const sess = "hold-upgrade"
	id := newCommandWindow(t, base, sess, "build", false, "sleep", "600")
	pid := panePIDs(t, base, sess)[id]
	switchTo := func(bin string) {
		t.Helper()
		before := helloImage(t, base)
		if _, out, err := daemonUpgrade(t, base, bin); err != nil {
			t.Fatalf("upgrade: %v %s", err, out)
		}
		after := awaitNewImage(t, base, before, 20*time.Second)
		if after.PID != before.PID || pid == 0 || panePIDs(t, base, sess)[id] != pid {
			t.Fatal("the daemon or the pane changed process")
		}
	}
	switchTo(tuiosBin)
	mustCall(t, base, "hold-thing", map[string]any{
		"id": "request-01", "things": []string{"checkout:" + checkoutIn(t, base, "repo")}, "reason": "build",
	})
	mustCall(t, base, "record-pane", map[string]any{"session": sess, "window": id, "out": filepath.Join(base, "build.cast")})
	out, err := tuiosCLI(t, base, "daemon", "upgrade", "--check", "--binary", old, "--json")
	var check struct {
		Live   bool   `json:"live"`
		Reason string `json:"reason"`
	}
	if err != nil || json.Unmarshal([]byte(out), &check) != nil || check.Live || !strings.Contains(check.Reason, "hold") {
		t.Errorf("the check missed the checkout hold: %v %s", err, out)
	}
	if _, out, err := daemonUpgrade(t, base, old); err == nil || !strings.Contains(out, "hold") {
		t.Fatalf("expected a refusal while the checkout is held: %v %s", err, out)
	}
	mustCall(t, base, "stop-recording", map[string]any{"session": sess, "window": id})
	mustCall(t, base, "hold-thing", map[string]any{"id": "request-01", "release": true})
	switchTo(old)
}
