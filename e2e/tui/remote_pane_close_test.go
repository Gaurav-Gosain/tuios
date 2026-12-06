package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func openFarSleeper(t *testing.T, base string, env []string, name, pidFile string) int {
	t.Helper()
	script := "set -m; sleep 600 & echo $! >" + pidFile + "; wait"
	if out, err := tuiosCLIEnv(t, base, env, "new-window", name, "-s", "near", "--host", "build", "--", "/bin/sh", "-c", script); err != nil {
		t.Fatalf("open %s on build: %v\n%s", name, err, out)
	}
	var pid int
	waitUntil(t, name+" wrote its pid on build", uiTimeout*2, func() (bool, string) {
		raw, err := os.ReadFile(pidFile)
		if err != nil {
			return false, err.Error()
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(raw)))
		return err == nil && pid > 1, string(raw)
	})
	return pid
}

// TestClosingAWindowOnAHostEndsItsProcessThere: closing a window that runs on
// build ends its program on build within seconds, as closing a local window
// does, and a second window on build that nobody closed keeps running. The
// program is a job in its own process group, which killing the shell alone
// does not reach.
//
// Negative control: in hostedPane.close, kill only hp.cmd.Process instead of
// calling killPaneTree, and the job on build outlives the close, so the first
// waitUntil fails.
func TestClosingAWindowOnAHostEndsItsProcessThere(t *testing.T) {
	base, _, env := endedRig(t)
	dir := t.TempDir()
	closed := openFarSleeper(t, base, env, "far-closed", filepath.Join(dir, "closed.pid"))
	kept := openFarSleeper(t, base, env, "far-kept", filepath.Join(dir, "kept.pid"))
	t.Cleanup(func() {
		for _, pid := range []int{closed, kept} {
			if processAlive(pid) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})

	if out, err := tuiosCLIEnv(t, base, env, "close-window", "-s", "near", "far-closed"); err != nil {
		t.Fatalf("close far-closed: %v\n%s", err, out)
	}
	waitUntil(t, "the closed window's process on build ends", 10*time.Second, func() (bool, string) {
		return !processAlive(closed), "pid " + strconv.Itoa(closed) + " still runs on build"
	})
	stayTrue(t, "the window nobody closed keeps running on build", 3*time.Second, func() (bool, string) {
		return processAlive(kept), "pid " + strconv.Itoa(kept) + " ended on build"
	})
}

func farWindow(base, session, name string) (map[string]any, string) {
	out, err := tuiosOut(base, "list-windows", "-s", session, "--json")
	if err != nil {
		return nil, out
	}
	var list struct {
		Windows []map[string]any `json:"windows"`
	}
	if json.Unmarshal([]byte(out), &list) != nil {
		return nil, out
	}
	for _, w := range list.Windows {
		if w["custom_name"] == name {
			return w, out
		}
	}
	return nil, out
}

// TestAWindowClosedDuringALinkDropEndsWhenTheLinkIsBack: the person closes a
// window on build while the link is down. Its process on build cannot be told
// at once, so it waits out the drop, and it ends soon after the link is back,
// well inside the ten minutes build keeps a pane for a lost owner.
//
// Negative control: make remotePane.closeFar give up after its first failed
// call, and the process on build outlives the reconnect, so the last
// waitUntil fails.
func TestAWindowClosedDuringALinkDropEndsWhenTheLinkIsBack(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	gate := filepath.Join(base, "link-down")
	env := []string{"TUIOS_SSH=" + writeGatedFakeSSH(t, base, remote, gate)}
	if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("create a session on build: %v\n%s", err, out)
	}
	writeOneHostConfig(t, base, tuiosBin)
	startHandoffDaemon(t, base, env...)
	newCommandWindow(t, base, "near", "anchor", false, "sh", "-c", "exec sleep 600")
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "build never came up")

	pid := openFarSleeper(t, base, env, "far-closed", filepath.Join(t.TempDir(), "closed.pid"))
	t.Cleanup(func() {
		if processAlive(pid) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})

	cutTheLink(t, gate)
	waitUntil(t, "far-closed says reconnecting", uiTimeout*2, func() (bool, string) {
		w, out := farWindow(base, "near", "far-closed")
		return w != nil && w["host_link"] == "reconnecting", out
	})
	if out, err := tuiosCLIEnv(t, base, env, "close-window", "-s", "near", "far-closed"); err != nil {
		t.Fatalf("close far-closed: %v\n%s", err, out)
	}
	stayTrue(t, "build keeps the process while the link is down", 2*time.Second, func() (bool, string) {
		return processAlive(pid), "pid " + strconv.Itoa(pid) + " ended on build with the link down"
	})

	openTheLink(t, gate)
	waitUntil(t, "the closed window's process on build ends after the link is back", uiTimeout*6, func() (bool, string) {
		return !processAlive(pid), "pid " + strconv.Itoa(pid) + " still runs on build"
	})
}
