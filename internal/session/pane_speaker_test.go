//go:build linux || darwin

package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func connOfPID(d *Daemon, pid int) *connState {
	cs := &connState{clientID: "peer " + strconv.Itoa(pid), peerPID: pid, done: make(chan struct{})}
	d.pinPeer(cs)
	return cs
}

func sleepInPane(t *testing.T, d *Daemon, session, window string) int {
	t.Helper()
	out := filepath.Join(t.TempDir(), "pid")
	runInPane(t, d, d.manager.GetSession(session), window, "sleep 300 & echo $! > '"+out+".tmp'; mv '"+out+".tmp' '"+out+"'")
	pid, err := strconv.Atoi(strings.TrimSpace(waitHelper(t, out)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	return pid
}

func detachedProcess(t *testing.T, env ...string) int {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", `/bin/sh -c 'echo $$; exec >/dev/null 2>&1 </dev/null; sleep 300 & wait' &`)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func endPeer(t *testing.T, d *Daemon, cs *connState) {
	t.Helper()
	if err := syscall.Kill(cs.peerPID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); !d.peerChanged(cs); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("setup: the process did not end")
		}
	}
}

func presentToken(d *Daemon, cs *connState, verb, window string) *verbError {
	_, verr := d.callVerb(cs, verb, map[string]any{"pane_id": window, "pane_token": d.manager.PaneToken(window)})
	return verr
}

// TestAConnectionLosesItsPaneWithItsProcess: a connection speaks for the pane
// it was opened from. When the process that opened it ends, what still holds
// the connection speaks for no pane, and the token of another pane does not
// change that.
func TestAConnectionLosesItsPaneWithItsProcess(t *testing.T) {
	skipWithoutPeerPID(t)
	d, _, a1, _, b1 := scopeFixture(t)
	setStrict(d, "read")
	admin := Grants(GrantAdmin)
	d.manager.grants.set(b1, &admin)
	for _, first := range []string{"", "pane-grants", "restrict-connection"} {
		for _, verb := range []string{"pane-grants", "restrict-connection"} {
			where := "first " + first + ", then " + verb
			cs := connOfPID(d, sleepInPane(t, d, "a", a1))
			if _, window := d.peerPane(cs); window != a1 {
				t.Fatalf("setup: the connection speaks for %q, want pane a", window)
			}
			if first != "" {
				if verr := presentToken(d, cs, first, a1); verr != nil {
					t.Fatalf("setup: %s: the token of its own pane was refused: %v", where, verr)
				}
			}
			if verr := presentToken(d, cs, verb, b1); verr == nil {
				t.Errorf("ASSERTION: %s: a connection of pane a took the token of pane b", where)
			}
			endPeer(t, d, cs)
			if verr := presentToken(d, cs, verb, b1); verr == nil {
				t.Errorf("ASSERTION: %s: a connection whose process ended took the token of pane b", where)
			}
			if fromPane, window := d.peerPane(cs); !fromPane || window != "" {
				t.Errorf("ASSERTION: %s: a connection whose process ended speaks for %q", where, window)
			}
			if pa := d.paneAuthority(cs); pa == nil || pa.inPane() || pa.grants.Has(GrantAdmin) {
				t.Errorf("ASSERTION: %s: a connection whose process ended holds %+v", where, pa)
			}
		}
	}
}

// TestAPaneThatIsStillStartingIsPlaced: the shell of a new pane can call tuios
// before the session lists the pane. Its process says which pane it is.
func TestAPaneThatIsStillStartingIsPlaced(t *testing.T) {
	skipWithoutPeerPID(t)
	d, _, _, _, _ := scopeFixture(t)
	pty, err := d.manager.GetSession("a").CreatePTY("starting", 80, 24, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs := connOfPID(d, pty.ShellPID())
	if _, window := d.peerPane(cs); window != "starting" {
		t.Errorf("ASSERTION: the shell of a new pane speaks for %q", window)
	}
}

// TestAPersonsConnectionIsNotThePersonAfterItsProcess: a connection that the
// person opened does not act as the person when its process is gone.
func TestAPersonsConnectionIsNotThePersonAfterItsProcess(t *testing.T) {
	skipWithoutPeerPID(t)
	d, _, _, _, _ := scopeFixture(t)
	cs := connOfPID(d, detachedProcess(t))
	if !d.mayActAsHuman(cs) {
		t.Fatal("setup: a process outside every pane is not the person")
	}
	endPeer(t, d, cs)
	if d.mayActAsHuman(cs) {
		t.Error("ASSERTION: a connection acts as the person after its process ended")
	}
}

// TestOnlyOneFunctionPlacesACaller: every handler asks peerPane which pane a
// connection speaks for. No other file reads the records behind that answer.
func TestOnlyOneFunctionPlacesACaller(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	reads := regexp.MustCompile(`paneBound\.Load|panePlaced\.(Load|Store)|EnvVar\([^)]*(PaneID|WindowID)|peerEnv\.Get\(envvars\.(PaneID|WindowID)|\.approvalPeer\.Load\(\); `)
	seen := false
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		found := reads.FindAllString(string(src), -1)
		if f == "pane_speaker.go" {
			seen = len(found) > 0
			continue
		}
		if len(found) > 0 {
			t.Errorf("ASSERTION: %s reads %v itself. Ask peerPane", f, found)
		}
	}
	if !seen {
		t.Error("setup: pane_speaker.go reads none of the records")
	}
}
