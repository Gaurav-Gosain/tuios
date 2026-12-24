//go:build linux || darwin

package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/xpty"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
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
	detached := connOfPID(d, detachedProcess(t))
	if verr := presentToken(d, detached, "restrict-connection", "starting"); verr != nil {
		t.Errorf("ASSERTION: the token of a pane that starts was refused: %v", verr)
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

// TestThePaneVariableProvesNoPane: any process can set TUIOS_PANE_ID. It says
// that the caller may come from a pane, and it gives no right of that pane.
func TestThePaneVariableProvesNoPane(t *testing.T) {
	skipWithoutPeerPID(t)
	d, _, _, a2, b1 := scopeFixture(t)
	setStrict(d, "read")
	admin, none := Grants(GrantAdmin), Grants(0)
	d.manager.grants.set(b1, &admin)
	cs := connOfPID(d, detachedProcess(t, envvars.PaneID+"="+b1))
	if fromPane, window := d.peerPane(cs); !fromPane || window != "" {
		t.Errorf("ASSERTION: TUIOS_PANE_ID alone speaks for %q (from a pane: %v)", window, fromPane)
	}
	if pa := d.paneAuthority(cs); pa == nil || pa.inPane() || pa.grants.Has(GrantAdmin) || !pa.grants.Has(GrantRead) {
		t.Errorf("ASSERTION: TUIOS_PANE_ID alone gives %+v, want the default grants and no pane", pa)
	}
	for _, verb := range []string{"pane-grants", "restrict-connection"} {
		if _, verr := d.callVerb(cs, verb, map[string]any{"pane_id": b1, "pane_token": "wrong"}); verr == nil {
			t.Errorf("ASSERTION: %s took a wrong token from a process with TUIOS_PANE_ID", verb)
		}
	}
	if _, verr := d.callVerb(cs, "request-access", map[string]any{"access": "respond", "reason": "x", "wait": false}); verr == nil {
		t.Error("ASSERTION: TUIOS_PANE_ID alone asked for access for that pane")
	}
	if verr := presentToken(d, cs, "pane-grants", b1); verr != nil {
		t.Errorf("the token of the pane was refused: %v", verr)
	} else if _, window := d.peerPane(cs); window != b1 {
		t.Errorf("a process with the token of pane b speaks for %q", window)
	}

	d.manager.grants.set(a2, &none)
	if pa := d.paneAuthority(connOfPID(d, detachedProcess(t, envvars.PaneID+"="+a2))); pa == nil || pa.grants != 0 {
		t.Errorf("ASSERTION: a process that left a pane with no grants holds %+v, want none", pa)
	}
}

// TestOnlyThePanesOwnTerminalNeedsNoToken: a program such as tmux gives what
// runs in it a terminal of its own, so the daemon cannot see the pane. A
// client there presents the pane's token. A client on the terminal of the pane
// does not have to.
func TestOnlyThePanesOwnTerminalNeedsNoToken(t *testing.T) {
	const outEnv = "TUIOS_TEST_TERMINAL_OUT"
	if out := os.Getenv(outEnv); out != "" {
		if err := os.WriteFile(out, []byte(strconv.FormatBool(processOnPaneTerminal())), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	skipWithoutPeerPID(t)
	run := func(own bool) string {
		t.Helper()
		pty, err := xpty.NewPty(80, 24)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = pty.Close() }()
		other, err := xpty.NewPty(80, 24)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = other.Close() }()
		pane := other
		if own {
			pane = pty
		}
		out := filepath.Join(t.TempDir(), "answer")
		cmd := exec.Command(os.Args[0], "-test.run", "^TestOnlyThePanesOwnTerminalNeedsNoToken$")
		cmd.Env = append(os.Environ(), outEnv+"="+out, envvars.PaneTTY+"="+pane.(*xpty.UnixPty).SlaveName())
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
		if err := pty.Start(cmd); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(got)
	}
	if got := run(true); got != "true" {
		t.Errorf("on the terminal of the pane = %s, want true", got)
	}
	if got := run(false); got != "false" {
		t.Errorf("on a terminal of its own = %s, want false", got)
	}
}

// TestTheTokenOfAClosedPaneGivesNothing: a token is good while its pane is
// open. After that, it places no connection, and a connection that it placed
// speaks for no pane.
func TestTheTokenOfAClosedPaneGivesNothing(t *testing.T) {
	d, sp, _, a2, _ := scopeFixture(t)
	setStrict(d, "read")
	before, cs := dialPlaced(t, d, sp)
	result(t, callP(before, t, "pane-grants", map[string]any{"pane_id": a2, "pane_token": d.manager.PaneToken(a2)}))
	result(t, callP(dialVerb(t, sp), t, "close-window", map[string]any{"session": "a", "window": a2}))
	if fromPane, window := d.peerPane(cs); !fromPane || window != "" {
		t.Errorf("ASSERTION: a connection speaks for %q after its pane closed", window)
	}
	if d.mayActAsHuman(cs) {
		t.Error("ASSERTION: a connection of a closed pane acts as the person")
	}
	for _, call := range []struct {
		verb   string
		params map[string]any
	}{
		{"restrict-connection", map[string]any{"scope": "own"}},
		{"restrict-connection", map[string]any{"scope": "all"}},
		{"pane-grants", map[string]any{}},
	} {
		c, cs := dialPlaced(t, d, sp)
		call.params["pane_id"], call.params["pane_token"] = a2, d.manager.PaneToken(a2)
		wantForbidden(t, call.verb+" with the token of a closed pane", callP(c, t, call.verb, call.params))
		if d.mayActAsHuman(cs) {
			t.Errorf("ASSERTION: after %s with the token of a closed pane, the connection acts as the person", call.verb)
		}
	}
}

// TestNoVerbTakesACallerInDoubtForAPane walks every verb, and each function
// that names the caller, with callers that only claim pane b. Pane b holds
// every grant and a pane in doubt holds none, so a verb that lets one through
// took it for pane b or for the person.
func TestNoVerbTakesACallerInDoubtForAPane(t *testing.T) {
	skipWithoutPeerPID(t)
	d, _, a1, _, b1 := scopeFixture(t)
	setStrict(d, "none")
	admin := Grants(GrantAdmin)
	d.manager.grants.set(b1, &admin)

	switched := connOfPID(d, sleepInPane(t, d, "a", a1))
	endPeer(t, d, switched)
	_ = presentToken(d, switched, "pane-grants", b1)
	_ = presentToken(d, switched, "restrict-connection", b1)
	bound := connOfPID(d, detachedProcess(t))
	if verr := presentToken(d, bound, "pane-grants", b1); verr != nil {
		t.Fatalf("setup: the token of pane b was refused: %v", verr)
	}
	ended := connOfPID(d, detachedProcess(t))
	if verr := presentToken(d, ended, "pane-grants", b1); verr != nil {
		t.Fatalf("setup: the token of pane b was refused: %v", verr)
	}
	endPeer(t, d, ended)
	callers := map[string]*connState{
		"a connection of pane a whose process ended, with the token of b": switched,
		"a process with only the variable of b":                           connOfPID(d, detachedProcess(t, envvars.PaneID+"="+b1)),
		"a connection of pane b whose process ended":                      ended,
	}

	params := func(verb string) map[string]any {
		out := map[string]any{}
		for _, p := range verbRegistry()[verb].params {
			switch p.Name {
			case "session":
				out[p.Name] = "b"
			case "window":
				out[p.Name] = b1
			case "wait":
				if p.Type == "boolean" {
					out[p.Name] = false
				}
			}
		}
		return out
	}
	verbs := knownVerbNames()
	slices.Sort(verbs)
	admitted := 0
	for _, verb := range verbs {
		if grantKind(verb) == scopeOpen {
			continue
		}
		raw, err := jsonx.Marshal(params(verb))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, verr := d.admitVerb(bound, verb, raw); verr == nil {
			admitted++
		}
		for name, cs := range callers {
			if _, _, verr := d.admitVerb(cs, verb, raw); verr == nil {
				t.Errorf("ASSERTION: %s: %s was let through", verb, name)
			}
		}
	}
	if admitted < len(verbs)/2 {
		t.Fatalf("setup: pane b itself was let through for %d of %d verbs", admitted, len(verbs))
	}

	sb := d.manager.GetSession("b")
	for name, cs := range callers {
		for _, verb := range []string{"pane-grants", "request-access", "restrict-connection"} {
			p := map[string]any{}
			if verb == "request-access" {
				p = map[string]any{"access": "respond", "reason": "x", "wait": false}
			}
			res, _ := d.callVerb(cs, verb, p)
			if m, _ := res.(map[string]any); m["window"] == b1 {
				t.Errorf("ASSERTION: %s: %s answers for pane b: %v", name, verb, m)
			}
		}
		if s := d.callerSession(cs); s == sb {
			t.Errorf("ASSERTION: %s: its session is b", name)
		}
		if ref := d.callerPaneRef(cs); ref != nil && ref.Window == b1 {
			t.Errorf("ASSERTION: %s: its pane is b", name)
		}
		if key := d.tmlCallerKey(cs); key == b1 {
			t.Errorf("ASSERTION: %s: its surfaces belong to pane b", name)
		}
		if key := d.peerConnKeyOf(cs); key.window == b1 {
			t.Errorf("ASSERTION: %s: its connections count for pane b", name)
		}
		for what, got := range map[string]string{"askerOf": d.askerOf(cs), "promptFrom": d.promptFrom(cs)} {
			if strings.Contains(got, shortID(b1)) {
				t.Errorf("ASSERTION: %s: %s says %q", name, what, got)
			}
		}
		if _, outside, code, _ := d.herdrPane(cs, "pane.report_agent", b1); code == "" {
			t.Errorf("ASSERTION: %s: a herdr report for pane b was taken (outside: %v)", name, outside)
		}
		if d.mayActAsHuman(cs) {
			t.Errorf("ASSERTION: %s: it acts as the person", name)
		}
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
