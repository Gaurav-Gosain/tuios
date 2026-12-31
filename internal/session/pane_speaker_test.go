//go:build linux || darwin

package session

import (
	"bufio"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/xpty"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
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

func paneTestSleeper(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" {
		return "/bin/sleep 300"
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), fakeCallerName)
	if err := os.Symlink(exe, name); err != nil {
		t.Fatal(err)
	}
	return shellQuote(name)
}

func detachedProcess(t *testing.T, env ...string) int {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", "exec env GOMAXPROCS=2 TUIOS_TEST_SLEEP=1 "+paneTestSleeper(t)+" >/dev/null 2>&1 </dev/null & echo $!")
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
	awaitExec(t, pid)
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
			if _, window := d.peerPane(cs).pane(); window != a1 {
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
			if fromPane, window := d.peerPane(cs).pane(); !fromPane || window != "" {
				t.Errorf("ASSERTION: %s: a connection whose process ended speaks for %q", where, window)
			}
			if pa := d.paneAuthority(cs); pa == nil || pa.inPane() || pa.grants != 0 {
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
	if _, window := d.peerPane(cs).pane(); window != "starting" {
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
	if fromPane, window := d.peerPane(cs).pane(); !fromPane || window != "" {
		t.Errorf("ASSERTION: TUIOS_PANE_ID alone speaks for %q (from a pane: %v)", window, fromPane)
	}
	if pa := d.paneAuthority(cs); pa == nil || pa.inPane() || pa.grants != 0 {
		t.Errorf("ASSERTION: TUIOS_PANE_ID alone gives %+v, want no grants and no pane", pa)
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
	} else if _, window := d.peerPane(cs).pane(); window != b1 {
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
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", "^TestOnlyThePanesOwnTerminalNeedsNoToken$")
		cmd.Env = append(os.Environ(), outEnv+"="+out, envvars.PaneTTY+"="+pane.(*xpty.UnixPty).SlaveName())
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
		if err := pty.Start(cmd); err != nil {
			t.Fatal(err)
		}
		go func() { _, _ = io.Copy(io.Discard, pty) }()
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
	if fromPane, window := d.peerPane(cs).pane(); !fromPane || window != "" {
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

// TestAClosedPaneLeavesNoRights: the grants of a pane went with its shell, and
// what was still connected from it then held the default.
func TestAClosedPaneLeavesNoRights(t *testing.T) {
	skipWithoutPeerPID(t)
	for _, tc := range []struct {
		strict []string
		how    string
	}{{nil, "exit"}, {nil, "close"}, {[]string{"read", "write", "fan"}, "exit"}, {[]string{"admin"}, "close"}} {
		where := strings.Join(tc.strict, ",") + " " + tc.how
		d, sp, a1, a2, b1 := scopeFixture(t)
		if tc.strict != nil {
			setStrict(d, tc.strict...)
		}
		none := Grants(0)
		d.manager.grants.set(a1, &none)
		cs := connOfPID(d, sleepInPane(t, d, "a", a1))
		if tc.how == "exit" {
			runInPane(t, d, d.manager.GetSession("a"), a1, "exit")
		} else {
			result(t, callP(dialVerb(t, sp), t, "close-window", map[string]any{"session": "a", "window": a1}))
		}
		for deadline := time.Now().Add(20 * time.Second); d.paneIsOpen(a1); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("setup: the pane did not end")
			}
		}
		late := connOfPID(d, detachedProcess(t))
		if verr := presentToken(d, late, "pane-grants", a1); verr == nil {
			t.Errorf("ASSERTION: %s: the token of the closed pane was taken", where)
		}
		for what, cs := range map[string]*connState{"its open connection": cs, "a new one with its token": late} {
			for verb, params := range map[string]map[string]any{
				"capture-pane": {"session": "a", "window": a2},
				"send-text":    {"session": "b", "window": b1, "text": "x"},
				"list-windows": {"session": "a"},
				"set-buffer":   {"data": "x"},
			} {
				raw, err := jsonx.Marshal(params)
				if err != nil {
					t.Fatal(err)
				}
				if _, _, verr := d.admitVerb(cs, verb, raw); verr == nil || verr.Code != ErrVerbForbidden {
					t.Errorf("ASSERTION: %s: %s may call %s: %v", where, what, verb, verr)
				}
			}
			if herr := d.herdrAllowed(cs, "server.agent_manifests"); herr == nil {
				t.Errorf("ASSERTION: %s: %s may read over the herdr socket", where, what)
			}
		}
	}
}

// TestACallerThatCannotBeReadHoldsNothing: a caller whose process had ended,
// or that the kernel does not name, held the default grants, and a person's
// connection kept every right after its process ended.
func TestACallerThatCannotBeReadHoldsNothing(t *testing.T) {
	skipWithoutPeerPID(t)
	for _, strict := range [][]string{nil, {"admin"}} {
		d, _, a1, _, _ := scopeFixture(t)
		if strict != nil {
			setStrict(d, strict...)
		}
		person := connOfPID(d, detachedProcess(t))
		if d.paneAuthority(person) != nil {
			t.Fatal("setup: a process outside every pane is not the person")
		}
		endPeer(t, d, person)
		for what, cs := range map[string]*connState{
			"a process that ended before it was read": connOfPID(d, deadPID(t)),
			"a caller the kernel does not name":       {clientID: "unread", peerUnread: true},
			"a person's connection after its process": person,
		} {
			if d.mayActAsHuman(cs) {
				t.Errorf("ASSERTION: %s acts as the person", what)
			}
			if pa := d.paneAuthority(cs); pa == nil || pa.grants != 0 {
				t.Errorf("ASSERTION: %s holds %+v, want no grants", what, pa)
			}
			if _, _, verr := d.admitVerb(cs, "capture-pane", []byte(`{"session":"a","window":"`+a1+`"}`)); verr == nil {
				t.Errorf("ASSERTION: %s may capture a pane", what)
			}
			if d.checkGrantMessage(cs, MsgList) == nil {
				t.Errorf("ASSERTION: %s may use the client protocol", what)
			}
			if d.eventInScope(cs, streamEvent{Type: EventAgentState, Session: "a"}) {
				t.Errorf("ASSERTION: %s gets events", what)
			}
		}
	}
}

// TestTheEnvironmentPlacesAProcessOutsideThePanesTree: what runs in tmux in a
// pane is not below the shell of the pane. Its environment holds the token of
// the pane, so it belongs to it, and when the pane is closed that token says
// nothing: the process counts by itself.
func TestTheEnvironmentPlacesAProcessOutsideThePanesTree(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp, a1, a2, b1 := scopeFixture(t)
	read := Grants(GrantRead)
	d.manager.grants.set(a2, &read)
	env := []string{envvars.PaneID + "=" + a2, envvars.PaneToken + "=" + d.manager.PaneToken(a2), envvars.Socket + "=" + sp}
	if by := d.peerPane(connOfPID(d, detachedProcess(t, env...))); by.window != a2 || by.via != "token" {
		t.Errorf("ASSERTION: a process with the token of pane a2 is %+v", by)
	}
	pa := d.paneAuthority(connOfPID(d, detachedProcess(t, env...)))
	if pa == nil || pa.grants != GrantRead {
		t.Errorf("ASSERTION: a process with the token of pane a2 holds %+v, want read", pa)
	}
	result(t, callP(dialVerb(t, sp), t, "close-window", map[string]any{"session": "a", "window": a2}))
	cs := connOfPID(d, detachedProcess(t, env...))
	for _, window := range []string{a1, b1} {
		session := d.sessionOfWindow(window)
		if _, _, verr := d.admitVerb(cs, "capture-pane", []byte(`{"session":"`+session+`","window":"`+window+`"}`)); verr != nil {
			t.Errorf("ASSERTION: a person whose tmux began in a closed pane is refused: %v", verr)
		}
	}
	if d.mayActAsHuman(cs) {
		t.Error("ASSERTION: a process with the variables of a pane acts as the person")
	}
}

// TestEveryClaimOfAPaneIsProvedOrGivesNothing: a process says which pane it
// comes from with TUIOS_PANE_ID, TUIOS_WINDOW_ID and TUIOS_PANE_TOKEN. A wrong
// token or a window id made it the person. This goes through every mix of the
// three, for each kind of process.
func TestEveryClaimOfAPaneIsProvedOrGivesNothing(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp, a1, a2, _ := scopeFixture(t)
	w3, err := d.manager.GetSession("a").AddDaemonWindow("Third", nil)
	if err != nil {
		t.Fatal(err)
	}
	gone := w3.ID
	result(t, callP(dialVerb(t, sp), t, "close-window", map[string]any{"session": "a", "window": gone}))
	for deadline := time.Now().Add(20 * time.Second); d.paneIsOpen(gone); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("setup: the pane did not close")
		}
	}
	token := d.manager.PaneToken
	ids := map[string]string{"missing": "-", "empty": "", "right": a1, "wrong": "no-such-pane", "another pane": a2, "a closed pane": gone}
	tokens := map[string]string{"missing": "-", "empty": "", "right": token(a1), "wrong": strings.Repeat("0", len(token(a1))), "another pane": token(a2), "a closed pane": token(gone)}
	type mix struct{ id, window, token string }
	sleeper := paneTestSleeper(t)
	var mixes []mix
	script := "set -e\n"
	for id := range ids {
		for window := range ids {
			for tok := range tokens {
				mixes = append(mixes, mix{id, window, tok})
				line := "env -i"
				for name, value := range map[string]string{envvars.PaneID: ids[id], envvars.WindowID: ids[window], envvars.PaneToken: tokens[tok]} {
					if value != "-" {
						line += " " + name + "='" + value + "'"
					}
				}
				n := strconv.Itoa(len(mixes))
				script += line + " GOMAXPROCS=2 TUIOS_TEST_SLEEP=1 " + sleeper + " >/dev/null 2>&1 </dev/null & echo $! > \"$1." + n + "\"\n"
				if len(mixes)%2 == 0 {
					script += "wait\n"
				}
			}
		}
	}
	file := filepath.Join(t.TempDir(), "claims.sh")
	if err := os.WriteFile(file, []byte(script+"wait\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	proves := func(m mix) (window string, claims bool) {
		open := map[string]string{"right": a1, "another pane": a2}
		window = open[m.token]
		for _, named := range []string{open[m.id], open[m.window]} {
			if named != "" && named != window {
				return "", true
			}
		}
		return window, window != ""
	}
	start := func(out string) *exec.Cmd {
		cmd := exec.Command("/bin/sh", file, out)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		return cmd
	}
	detached := func(out string) int {
		pid := out + ".pid"
		cmd := exec.Command("/bin/sh", "-c", "/bin/sh '"+file+"' '"+out+"' & echo $! >'"+pid+"'")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		n, err := strconv.Atoi(strings.TrimSpace(waitHelper(t, pid)))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for kind, tc := range map[string]struct {
		run  func(out string)
		want func(m mix) caller
	}{
		"a process outside every pane": {func(out string) { detached(out) }, func(m mix) caller {
			window, claims := proves(m)
			switch {
			case window != "":
				return caller{kind: callerPane, window: window}
			case claims:
				return caller{}
			}
			return caller{kind: callerPerson}
		}},
		"a process in the pane": {func(out string) {
			runInPane(t, d, d.manager.GetSession("a"), a1, "/bin/sh '"+file+"' '"+out+"'")
		}, func(mix) caller { return caller{kind: callerPane, window: a1} }},
		"an exec line": {func(out string) {
			cmd := start(out)
			if err := d.startExecGroup(cmd); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		}, func(m mix) caller {
			if window, _ := proves(m); window != "" {
				return caller{kind: callerPane, window: window}
			}
			return caller{kind: callerProgram}
		}},
		"a hook of the person's client": {func(out string) {
			client := connOfPID(d, detached(out))
			client.attached, client.isTUIClient = true, true
			d.clientsMu.Lock()
			d.clients[client.clientID] = client
			d.clientsMu.Unlock()
			t.Cleanup(func() {
				d.clientsMu.Lock()
				delete(d.clients, client.clientID)
				d.clientsMu.Unlock()
			})
		}, func(m mix) caller {
			window, claims := proves(m)
			switch {
			case window != "":
				return caller{kind: callerPane, window: window}
			case claims:
				return caller{kind: callerProgram}
			}
			return caller{kind: callerPerson}
		}},
	} {
		out := filepath.Join(t.TempDir(), "pids")
		tc.run(out)
		for i, m := range mixes {
			pid := readSleeperPID(t, out+"."+strconv.Itoa(i+1))
			awaitExec(t, pid)
			cs, want := connOfPID(d, pid), tc.want(m)
			if got := d.peerPane(cs); got.kind != want.kind || got.window != want.window {
				t.Errorf("ASSERTION: %s, pane id %s, window id %s, token %s: caller %+v, want %+v", kind, m.id, m.window, m.token, got, want)
			}
			if person := d.paneAuthority(cs) == nil; person != (want.kind == callerPerson) {
				t.Errorf("ASSERTION: %s, pane id %s, window id %s, token %s: every right: %v", kind, m.id, m.window, m.token, person)
			}
			if human := d.mayActAsHuman(cs); human && want.kind != callerPerson {
				t.Errorf("ASSERTION: %s, pane id %s, window id %s, token %s: it acts as the person", kind, m.id, m.window, m.token)
			}
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}

func readSleeperPID(t *testing.T, file string) int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		b, err := os.ReadFile(file)
		if err == nil && strings.HasSuffix(string(b), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err == nil && pid > 1 {
				return pid
			}
		}
	}
	t.Fatal("The helper did not report a process ID.")
	return 0
}

func awaitExec(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if v, ok := procinfo.EnvVar(pid, "TUIOS_TEST_SLEEP"); ok && v == "1" {
			return
		}
	}
	t.Fatalf("Cannot read the environment marker from process %d.", pid)
}

// TestATokenFromBeforeARestartProvesItsPane: tmux in a pane lives longer than
// the daemon. The pane comes back with its id, so the old token must place the
// person there and not shut them out. The saved state holds no token.
func TestATokenFromBeforeARestartProvesItsPane(t *testing.T) {
	skipWithoutPeerPID(t)
	before, _ := startTestDaemon(t)
	sess := makeSessionWithWindow(t, before, "back")
	window := sess.GetState().Windows[0].ID
	token := before.manager.PaneToken(window)
	state := sess.ResurrectionState()
	raw, err := jsonx.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), token) {
		t.Fatal("ASSERTION: the saved state holds the token of a pane")
	}
	for restart := range 2 {
		d, sp := startTestDaemon(t)
		sess, err := d.restoreSession(state)
		if err != nil {
			t.Fatal(err)
		}
		if d.manager.PaneToken(window) == token {
			t.Fatal("setup: the new daemon gives the old token")
		}
		cs := connOfPID(d, detachedProcess(t, envvars.PaneID+"="+window, envvars.WindowID+"="+window, envvars.PaneToken+"="+token))
		if by := d.peerPane(cs); by.kind != callerPane || by.window != window {
			t.Errorf("ASSERTION: after restart %d the old token gives %+v, want its pane", restart+1, by)
		}
		c, err := DialVerbClientAt(sp, "test")
		if err != nil {
			t.Fatal(err)
		}
		if !daemonKnowsToken(c, window, token) {
			t.Errorf("ASSERTION: after restart %d the daemon does not prove that it gave the old token", restart+1)
		}
		if daemonKnowsToken(c, window, strings.Repeat("0", len(token))) {
			t.Error("ASSERTION: the daemon proves a token that it did not give")
		}
		for _, start := range []string{"", paneTokenProof(token)[:proofStartLen-1], strings.Repeat("0", proofStartLen)} {
			raw, err := c.Call("pane-grants", map[string]any{"prove_pane": window, "proof_start": start})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), paneTokenProof(token)) {
				t.Errorf("ASSERTION: the daemon names an old token to a caller that shows %q of it", start)
			}
		}
		_ = c.Close()
		for _, w := range sess.GetState().Windows {
			if w.PaneProofs != nil {
				t.Error("ASSERTION: a client can read the hashes of the old tokens")
			}
		}
		state = sess.ResurrectionState()
	}
}

// TestAnOldTokenRefusalSaysWhatToDo: a person in a tmux from before a restart
// that kept no old token was told that the pane is closed, which is not true.
func TestAnOldTokenRefusalSaysWhatToDo(t *testing.T) {
	skipWithoutPeerPID(t)
	d, _, a1, a2, _ := scopeFixture(t)
	for name, env := range map[string][]string{
		"an old token":         {envvars.PaneID + "=" + a1, envvars.WindowID + "=" + a1, envvars.PaneToken + "=" + strings.Repeat("0", 32)},
		"no token":             {envvars.PaneID + "=" + a1},
		"another pane's token": {envvars.PaneID + "=" + a1, envvars.PaneToken + "=" + d.manager.PaneToken(a2)},
	} {
		_, _, verr := d.admitVerb(connOfPID(d, detachedProcess(t, env...)), "list-windows", nil)
		if verr == nil {
			t.Fatalf("ASSERTION: %s: the call is not refused", name)
		}
		if !strings.Contains(verr.Message, "pane "+shortWindowID(a1)) || verr.Hint == nil || !strings.Contains(verr.Hint.Detail, refreshTmuxToken) {
			t.Errorf("ASSERTION: %s: the refusal does not name the pane and the step that helps: %s %+v", name, verr.Message, verr.Hint)
		}
	}
}

// TestACallerWithoutAPidKeepsTheDefault: Windows says that a caller is in some
// pane and not in which one. Such a caller keeps the default until it presents
// its token, and it is never the person.
func TestACallerWithoutAPidKeepsTheDefault(t *testing.T) {
	d, sp, a1, _, _ := scopeFixture(t)
	d.setApprovalPeer(nil)
	d.paneJob.Store(&paneJob{pidOf: func(net.Conn) int { return 1 }, member: func(int) (bool, bool) { return false, false }})
	c, cs := dialPlaced(t, d, sp)
	result(t, callP(c, t, "capture-pane", map[string]any{"session": "a", "window": a1}))
	if d.mayActAsHuman(cs) {
		t.Error("ASSERTION: a caller that may be in a pane acts as the person")
	}
	none := Grants(0)
	d.manager.grants.set(a1, &none)
	if verr := presentToken(d, cs, "pane-grants", a1); verr != nil {
		t.Fatal(verr)
	}
	wantForbidden(t, "capture with the token of a pane with no grants", callP(c, t, "capture-pane", map[string]any{"session": "a", "window": a1}))
}

// TestACallerInSomePaneHoldsWhatEveryPaneHolds: on Windows a caller can be in a
// pane that tuios cannot name. A pane with few grants must gain nothing when it
// hides its token, also after it closed.
func TestACallerInSomePaneHoldsWhatEveryPaneHolds(t *testing.T) {
	d, sp, a1, a2, b1 := scopeFixture(t)
	d.setApprovalPeer(nil)
	d.manager.grants.keepClosedLimits()
	d.paneJob.Store(&paneJob{pidOf: func(net.Conn) int { return 1 }, member: func(int) (bool, bool) { return true, true }, works: true})
	c, cs := dialPlaced(t, d, sp)
	holds := func(when string, want Grants) {
		t.Helper()
		if got := d.paneAuthority(cs).grants; !got.Covers(want) || !want.Covers(got) {
			t.Errorf("ASSERTION: %s: a caller in some pane holds %v, want %v", when, got, want)
		}
	}
	give := func(window string, g Grants) { d.manager.grants.set(window, &g) }
	capture := map[string]any{"session": "a", "window": a1}
	holds("no pane is limited", GrantAdmin)
	give(b1, GrantAdmin|GrantRespond)
	holds("one pane has more than the default", GrantAdmin)
	give(a1, GrantRead|GrantWrite)
	holds("one pane has read and write", GrantRead|GrantWrite)
	give(a2, GrantRead|GrantMail)
	holds("another pane has read and mail", GrantRead)
	give(a1, 0)
	holds("one pane has nothing", 0)
	wantForbidden(t, "capture while one pane has nothing", callP(c, t, "capture-pane", capture))
	give(a1, GrantAdmin)
	give(a2, GrantAdmin)
	holds("the limits are gone", GrantAdmin)
	result(t, callP(c, t, "capture-pane", capture))
	give(a2, 0)
	e, _ := d.manager.grants.lookup(a2)
	d.manager.grants.remove(a2, e.ptyID)
	holds("the limited pane closed", 0)
	wantForbidden(t, "capture after the limited pane closed", callP(c, t, "capture-pane", capture))
	if verr := presentToken(d, cs, "pane-grants", a1); verr != nil {
		t.Fatal(verr)
	}
	holds("the caller shows the token of an open pane", GrantAdmin)
}

// TestWhatTheDaemonStartsForThePersonKeepsTheDefault: the person sets up a
// hook, so what it runs may use tuios. Any other child of the daemon, such as
// git or a proxy command, holds nothing.
func TestWhatTheDaemonStartsForThePersonKeepsTheDefault(t *testing.T) {
	skipWithoutPeerPID(t)
	d, _, a1, _, _ := scopeFixture(t)
	child := exec.Command("/bin/sleep", "300")
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	capture := []byte(`{"session":"a","window":"` + a1 + `"}`)
	if _, _, verr := d.admitVerb(connOfPID(d, child.Process.Pid), "capture-pane", capture); verr == nil {
		t.Error("ASSERTION: a child of the daemon in no pane may capture one")
	}
	start := processStart(child.Process)
	d.hookStarts = func(pid int) (uint64, bool) { return start, pid == child.Process.Pid }
	hook := connOfPID(d, child.Process.Pid)
	if _, _, verr := d.admitVerb(hook, "capture-pane", capture); verr != nil {
		t.Errorf("a hook of the person may not capture a pane: %v", verr)
	}
	if d.mayActAsHuman(hook) {
		t.Error("ASSERTION: a hook acts as the person")
	}
}

// TestATokenGoesOnlyToTheDaemonThatGaveIt: a command sent the token of its
// pane to every socket that it connected to.
func TestATokenGoesOnlyToTheDaemonThatGaveIt(t *testing.T) {
	d, sp, _, a2, _ := scopeFixture(t)
	_, other := startTestDaemon(t)
	d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	token := d.manager.PaneToken(a2)
	present := func(socket, own, id, token string) (calls []string) {
		t.Helper()
		conn, relay := net.Pipe()
		up, err := net.Dial("unix", socket)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			lines := bufio.NewReader(relay)
			for {
				line, err := lines.ReadString('\n')
				if err != nil {
					_ = up.Close()
					return
				}
				calls = append(calls, line)
				_, _ = io.WriteString(up, line)
			}
		}()
		go func() { _, _ = io.Copy(relay, up) }()
		c := daemonclient.New(conn, nil)
		if err := c.Hello("test"); err != nil {
			t.Fatal(err)
		}
		env := map[string]string{envvars.PaneID: id, envvars.PaneToken: token, envvars.Socket: own}
		if err := presentPaneToken(c, false, func(k string) string { return env[k] }, socket); err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
		<-done
		return calls
	}
	sent := func(calls []string) bool { return strings.Contains(strings.Join(calls, ""), token) }
	if !sent(present(sp, sp, a2, token)) {
		t.Error("the daemon that gave the token did not get it")
	}
	if sent(present(other, sp, a2, token)) {
		t.Error("ASSERTION: another socket got the token")
	}
	if sent(present(other, other, a2, token)) {
		t.Error("ASSERTION: another daemon on the same path got the token")
	}
	result(t, callP(dialVerb(t, sp), t, "close-window", map[string]any{"session": "a", "window": a2}))
	if sent(present(sp, sp, a2, token)) {
		t.Error("ASSERTION: the token of a closed pane was sent")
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

// TestAnExecLineIsKnownByItsProcess: an exec line holds the default because the
// daemon started its shell. Another process that has the same pid later does not.
func TestAnExecLineIsKnownByItsProcess(t *testing.T) {
	skipWithoutPeerPID(t)
	d, _, a1, _, _ := scopeFixture(t)
	line := exec.Command("/bin/sleep", "300")
	line.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := d.startExecGroup(line); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = line.Process.Kill(); _ = line.Wait() })
	capture := []byte(`{"session":"a","window":"` + a1 + `"}`)
	if _, _, verr := d.admitVerb(connOfPID(d, line.Process.Pid), "capture-pane", capture); verr != nil {
		t.Errorf("an exec line may not capture a pane: %v", verr)
	}
	d.execGroupsMu.Lock()
	d.execGroups[line.Process.Pid]--
	d.execGroupsMu.Unlock()
	if _, _, verr := d.admitVerb(connOfPID(d, line.Process.Pid), "capture-pane", capture); verr == nil {
		t.Error("ASSERTION: a process with the pid of an ended exec line may capture a pane")
	}
}
