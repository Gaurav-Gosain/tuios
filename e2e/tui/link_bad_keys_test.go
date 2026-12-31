package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

const keyLatencyBudget = 3 * time.Second

func TestLocalKeysDoNotWaitOnABadLink(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	dump := filepath.Join(t.TempDir(), "client-stderr.log")
	env := []string{"TUIOS_SSH=" + ssh, "GOTRACEBACK=all"}

	if out, err := tuiosCLI(t, remote, "new", "far-busy", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	term := startIn(t, base, startOpts{
		args: []string{"new", "home"},
		env:  env,
		wrap: []string{"/bin/sh", "-c", "exec \"$@\" 2>>" + posixQuote(dump), "sh"},
	})
	waitBoot(t, term)
	toggleSidebarViaPalette(t, term)
	railShows(t, term, "far-busy")
	if out, err := tuiosCLIEnv(t, base, env, "new-window", "faraway", "-s", "home", "--host", "build"); err != nil {
		t.Fatalf("create a window on build: %v\n%s", err, out)
	}
	if err := term.WaitForText("build:faraway", uiTimeout); err != nil {
		t.Fatalf("the far window never appeared: %v\n%s", err, term.Snapshot())
	}
	newWindow(t, term)
	enableTiling(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "echo LOCAL-\"\"$XDG_RUNTIME_DIR", "LOCAL-"+xdgDir(base, "XDG_RUNTIME_DIR"), shellTimeout)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() { shakeTheLink(t, stop) })
	stopShaking := sync.OnceFunc(func() { close(stop); wg.Wait() })
	t.Cleanup(stopShaking)

	end := time.Now().Add(scaled(20 * time.Second))
	worst := time.Duration(0)
	for n := 1; time.Now().Before(end); n++ {
		marker := fmt.Sprintf("KEY%04d", n)
		if n%3 == 0 {
			cols := 120 - 2*(n/3%2)
			if err := term.Resize(cols, 40); err != nil {
				t.Fatalf("resize the terminal: %v", err)
			}
		}
		began := time.Now()
		if err := term.SendKeys("echo "+splitMarker(marker), tuitest.Enter); err != nil {
			t.Fatalf("type command %d: %v", n, err)
		}
		if err := term.WaitForText(marker, scaled(keyLatencyBudget)); err != nil {
			stuck := time.Since(began)
			dumps := goroutineDumps(t, base, term.Pid(), dump)
			stopShaking()
			t.Fatalf("ASSERTION: command %d typed into a pane on this machine did not come back in %v while the link to build was bad. Keys must not wait on a link.\n%s\n%s",
				n, stuck.Round(time.Millisecond), term.Snapshot(), dumps)
		}
		worst = max(worst, time.Since(began))
	}
	stopShaking()
	t.Logf("the slowest command came back in %v", worst.Round(time.Millisecond))
	out, _ := tuiosCLI(t, base, "hosts")
	t.Logf("tuios hosts after the test:\n%s", out)
	alive(t, term, "after typing through a bad link")
}

func shakeTheLink(t *testing.T, stop <-chan struct{}) {
	wait := func(d time.Duration) bool {
		select {
		case <-stop:
			return false
		case <-time.After(d):
			return true
		}
	}
	for round := 0; ; round++ {
		pids := testProxies(t)
		if round%2 == 0 {
			for _, pid := range pids {
				_ = syscall.Kill(pid, syscall.SIGSTOP)
			}
			ok := wait(6 * time.Second)
			for _, pid := range pids {
				_ = syscall.Kill(pid, syscall.SIGCONT)
			}
			if !ok {
				return
			}
		} else {
			for _, pid := range pids {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
		if !wait(2 * time.Second) {
			return
		}
	}
}

func goroutineDumps(t *testing.T, base string, client int, clientStderr string) string {
	t.Helper()
	daemonLog := filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log")
	var daemonPid int
	_ = filepath.WalkDir(xdgDir(base, "XDG_RUNTIME_DIR"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".pid") && daemonPid == 0 {
			if b, rerr := os.ReadFile(p); rerr == nil {
				_, _ = fmt.Sscan(strings.TrimSpace(string(b)), &daemonPid)
			}
		}
		return nil
	})
	for _, pid := range []int{client, daemonPid} {
		if pid > 0 {
			_ = syscall.Kill(pid, syscall.SIGQUIT)
		}
	}
	read := func(p, marker string) string {
		var s string
		waitUntil(t, "a goroutine dump in "+p, 10*time.Second, func() (bool, string) {
			b, _ := os.ReadFile(p)
			s = string(b)
			return strings.Contains(s, marker), fmt.Sprintf("%d bytes", len(b))
		})
		if i := strings.Index(s, "SIGQUIT"); i >= 0 {
			s = s[i:]
		}
		return s
	}
	return "client goroutines:\n" + read(clientStderr, "goroutine ") +
		"\ndaemon goroutines (pid " + fmt.Sprint(daemonPid) + "):\n" + read(daemonLog, "SIGQUIT")
}

// TestKeysLostWithALinkAreDroppedAndThePersonIsTold is what happens to input
// that waits for a pane on build when the link drops under it. It must not be
// sent later on the new link: keys typed into a shell long before can run a
// command the person no longer means. The person is told once, in the dock,
// and the resize verb that waited on the stalled link says it failed.
//
// Drain the attach resize with a shell round trip. Leave tee running in front
// of the stopped proxy so we can see the actual resize request. A local PTY
// log entry can belong to another resize and precedes the remote queue.
// Once the request is on the wire, send-text queues behind it. Kill the proxy.
//
// Negative controls: send the waiting input on the new connection, and
// LOSTKEYS-7 runs on build after the link is back. Remove the notice, and the
// dock never says it. Answer "resized" without waiting, and the resize verb
// passes. See NEGATIVE_CONTROLS.md.
func TestKeysLostWithALinkAreDroppedAndThePersonIsTold(t *testing.T) {
	checkKeysLostWithLink(t, false)
}

// The local write succeeded, but the stopped proxy cannot pass the keys
// to the remote daemon. Only the resume reply can reveal this loss.
func TestKeysLostInTransitAreReportedOnReattach(t *testing.T) {
	checkKeysLostWithLink(t, true)
}

func checkKeysLostWithLink(t *testing.T, inTransit bool) {
	t.Helper()
	requireReal(t, "real ssh or sshd")
	wire := filepath.Join(t.TempDir(), "to-build")
	base, _, env := endedRigWithSSH(t, "tee -a "+posixQuote(wire)+` | /bin/sh -c "$*"`)
	openFarShell(t, base, env, "far-pane")
	term := startIn(t, base, startOpts{args: []string{"attach", "near"}, env: env, cols: 140, rows: 32})
	if err := term.WaitForText("far-pane", uiTimeout); err != nil {
		t.Fatalf("the client never drew the session: %v\n%s", err, term.Snapshot())
	}

	mustCall(t, base, "send-text", map[string]any{"session": "near", "window": "far-pane", "text": "echo A\"\"TTACHED\n"})
	if err := term.WaitForText("ATTACHED", uiTimeout); err != nil {
		t.Fatalf("The pane did not answer after attach. %v\n%s", err, term.Snapshot())
	}
	daemonLog := filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log")
	const reattached = "on build is reattached"
	before := countIn(daemonLog, reattached)
	proxies := testProxies(t)
	if len(proxies) == 0 {
		t.Fatal("The test found no proxy for build.")
	}
	dropLink := sync.OnceFunc(func() {
		for _, pid := range proxies {
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
				t.Errorf("The test could not kill the proxy. %v", err)
			}
		}
	})
	defer dropLink()
	for _, pid := range proxies {
		if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
			t.Fatalf("The test could not stop the proxy. %v", err)
		}
	}
	const command = "echo LOST\"\"KEYS-7\n"
	sendCommand := func() {
		t.Helper()
		mustCall(t, base, "send-text", map[string]any{"session": "near", "window": "far-pane", "text": command})
	}
	if inTransit {
		sendCommand()
		waitUntil(t, "the command reaches the stopped link", uiTimeout, func() (bool, string) {
			return countIn(wire, command) == 1, "The link has no copy of the command."
		})
	}
	resized := make(chan error, 1)
	go func() {
		_, err := callVerb(t, base, "resize", map[string]any{"session": "near", "window": "far-pane", "width": 61, "height": 17})
		resized <- err
	}()
	waitUntil(t, "the stopped link has the resize request for far-pane", uiTimeout, func() (bool, string) {
		b, err := os.ReadFile(wire)
		if err != nil {
			return false, err.Error()
		}
		for line := range strings.SplitSeq(string(b), "\n") {
			if containsAll(line, `"resize-pane"`, `"width":61`, `"height":17`) {
				return true, ""
			}
		}
		return false, "The link has no request for 61 by 17 cells."
	})
	if !inTransit {
		sendCommand()
	}
	dropLink()

	select {
	case err := <-resized:
		if err == nil || !strings.Contains(err.Error(), "host_unreachable") {
			t.Errorf("ASSERTION: the resize verb said the size was taken while the link was down: %v", err)
		}
	case <-time.After(scaled(uiTimeout * 2)):
		t.Errorf("ASSERTION: the resize verb never answered")
	}
	if err := term.WaitForText("Some keys did not reach far-pane on build. The link dropped.", uiTimeout*2); err != nil {
		saveFrame(t, term, "keys-lost-notice")
		w, _ := farPane(base)
		t.Fatalf("ASSERTION: The dock did not show the warning for far-pane. Lost count=%v, link=%v. %v\n%s",
			w["host_keys_lost"], w["host_link"], err, term.Snapshot())
	}
	saveFrame(t, term, "keys-lost-notice")
	waitUntil(t, "list-windows counts the lost keys and far-pane is back", uiTimeout*3, func() (bool, string) {
		w, out := farPane(base)
		lost, _ := w["host_keys_lost"].(float64)
		return countIn(daemonLog, reattached) > before && lost == 1 && w["host_link"] == nil, out
	})

	mustCall(t, base, "send-text", map[string]any{"session": "near", "window": "far-pane", "text": "echo BACK-\"\"FAR\n"})
	waitUntil(t, "far-pane answers after the link is back", uiTimeout*2, func() (bool, string) {
		out, _ := tuiosOut(base, "capture-pane", "-s", "near", "-w", "far-pane")
		return strings.Contains(out, "\nBACK-FAR"), out
	})
	stayTrue(t, "the lost command is not sent on the new link", 3*time.Second, func() (bool, string) {
		out, _ := tuiosOut(base, "capture-pane", "-s", "near", "-w", "far-pane")
		return !strings.Contains(out, "LOSTKEYS-7"), out
	})
	alive(t, term, "after keys were lost with the link")
}

func countIn(path, s string) int {
	b, _ := os.ReadFile(path)
	return strings.Count(string(b), s)
}
