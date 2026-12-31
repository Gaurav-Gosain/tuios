package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestHerdrWorktreeOpenChecksTheCallerFirst: worktree.open runs git, so a
// pane that may not list worktrees is refused before git runs. It learns
// nothing of whether a branch exists: a branch that exists and one that
// does not both answer forbidden.
func TestHerdrWorktreeOpenChecksTheCallerFirst(t *testing.T) {
	d, sp, a1, _, _ := scopeFixture(t)
	d.manager.SetPanePermissions(config.ResolvedPermissions{Strict: true, Grants: []string{}})
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	repo := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("-c", "user.name=t", "-c", "user.email=t@t.invalid", "commit", "-q", "--allow-empty", "-m", "x")
	git("worktree", "add", "-q", "-b", "secret-branch", filepath.Join(t.TempDir(), "wt"))
	for _, branch := range []string{"secret-branch", "no-such-branch"} {
		if _, e := herdrCallAs(t, sp, "worktree.open", map[string]any{"cwd": repo, "branch": branch}); !strings.HasPrefix(e, "forbidden") {
			t.Errorf("worktree.open of %s from a pane with no grants answered %q, want forbidden", branch, e)
		}
	}
	if _, e := herdrCallAs(t, sp, "events.subscribe", map[string]any{"subscriptions": []any{
		map[string]any{"type": "pane.agent_status_changed", "pane_id": "w000000000000:p000000000000"},
	}}); !strings.HasPrefix(e, "forbidden") {
		t.Errorf("a subscription for an unknown pane from a pane with no grants answered %q, want forbidden", e)
	}
}

// TestHerdrPluginStatsNeedsAdmin: plugin.stats is listed as herdrAdmin, and
// herdrAllowed does not check that class, so the handler must. A pane
// without admin is refused, as for plugin.log.list. A pane with admin and
// the person outside every pane get the rows.
//
// Negative control: with the grant check cut from herdrPluginStats, the
// pane that holds read gets the rows.
func TestHerdrPluginStatsNeedsAdmin(t *testing.T) {
	d, sp, a1, _, _ := scopeFixture(t)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	for _, grants := range [][]string{{}, {"read"}} {
		setStrict(d, grants...)
		for _, method := range []string{"plugin.stats", "plugin.log.list"} {
			params := map[string]any{}
			if method == "plugin.log.list" {
				params["plugin_id"] = "t.none"
			}
			if _, e := herdrCallAs(t, sp, method, params); !strings.HasPrefix(e, "forbidden") || !strings.Contains(e, "admin grant") {
				t.Errorf("%s from a pane holding %v answered %q, want forbidden naming the admin grant", method, grants, e)
			}
		}
	}
	setStrict(d, "read", "admin")
	if res, e := herdrCallAs(t, sp, "plugin.stats", map[string]any{}); e != "" || res["type"] != "plugin_stats" {
		t.Errorf("plugin.stats from a pane holding admin answered %v %q, want the rows", res, e)
	}
	d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	setStrict(d, "read")
	if res, e := herdrCallAs(t, sp, "plugin.stats", map[string]any{}); e != "" || res["type"] != "plugin_stats" {
		t.Errorf("plugin.stats from outside every pane answered %v %q, want the rows", res, e)
	}
}

func herdrGoroutinesSettle(limit int, within time.Duration) int {
	deadline := time.Now().Add(within)
	for {
		n := runtime.NumGoroutine()
		if n < limit || time.Now().After(deadline) {
			return n
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TestWaitsEndWithTheirClient: a wait whose client closes the connection
// ends, on the herdr socket and on the verb socket, instead of holding its
// goroutine and event subscription until a timeout an hour away. A timeout
// past 24 hours, or one that would overflow, is refused.
func TestWaitsEndWithTheirClient(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "w")
	w := sess.GetState().Windows[0].ID
	time.Sleep(200 * time.Millisecond)
	before := runtime.NumGoroutine()
	const n = 20
	for i := range 2 * n {
		var conn net.Conn
		var err error
		var line []byte
		if i%2 == 0 {
			conn, err = net.Dial("unix", HerdrSocketPath(sp))
			line, _ = json.Marshal(map[string]any{"id": "x", "method": "pane.wait_for_output", "params": map[string]any{
				"pane_id": herdrPaneID(sess.ID, w), "source": "recent",
				"match": map[string]any{"type": "substring", "value": "never-printed-zzz"}, "timeout_ms": 3_600_000}})
		} else {
			conn, err = net.Dial("unix", sp)
			line, _ = json.Marshal(map[string]any{"id": 1, "verb": "wait-for", "params": map[string]any{
				"session": "w", "window": w, "condition": "window-output", "pattern": "never-printed-zzz", "timeout": 3_600_000}})
		}
		if err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Write(append(line, '\n'))
		time.Sleep(10 * time.Millisecond)
		_ = conn.Close()
	}
	if after := herdrGoroutinesSettle(before+n/2, 5*time.Second); after >= before+n/2 {
		t.Errorf("%d goroutines before, %d after %d waits whose clients closed: the waits outlived their clients", before, after, 2*n)
	}
	for _, timeout := range []int64{86_400_001, 1 << 62} {
		start := time.Now()
		_, e := herdrCallAs(t, sp, "pane.wait_for_output", map[string]any{
			"pane_id": herdrPaneID(sess.ID, w), "source": "recent",
			"match": map[string]any{"type": "substring", "value": "never-printed-zzz"}, "timeout_ms": timeout})
		if !strings.HasPrefix(e, "invalid_params") || time.Since(start) > 5*time.Second {
			t.Errorf("timeout_ms %d answered %q after %v, want invalid_params at once", timeout, e, time.Since(start))
		}
	}
}

// TestHerdrConnectionsPerCallerAreCapped: one process holds at most
// herdrConnsPerCaller connections on the herdr socket at once. The one over
// the cap is answered rate_limited, and not a broken pipe.
func TestHerdrConnectionsPerCallerAreCapped(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "w")
	pane := herdrPaneID(sess.ID, sess.GetState().Windows[0].ID)
	wait, _ := json.Marshal(map[string]any{"id": "x", "method": "pane.wait_for_output", "params": map[string]any{
		"pane_id": pane, "source": "recent",
		"match": map[string]any{"type": "substring", "value": "never-printed-zzz"}, "timeout_ms": 600_000}})
	var held []net.Conn
	defer func() {
		for _, c := range held {
			_ = c.Close()
		}
	}()
	hold := func() net.Conn {
		c, err := net.Dial("unix", HerdrSocketPath(sp))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write(append(wait, '\n')); err != nil {
			t.Fatal(err)
		}
		return c
	}
	alive := func(c net.Conn) bool {
		_ = c.SetReadDeadline(time.Now().Add(time.Millisecond))
		_, err := c.Read(make([]byte, 1))
		var ne net.Error
		return errors.As(err, &ne) && ne.Timeout()
	}
	for range herdrConnsPerCaller {
		held = append(held, hold())
	}
	count := func() int {
		d.herdrConns.mu.Lock()
		defer d.herdrConns.mu.Unlock()
		return d.herdrConns.n[os.Getpid()]
	}
	deadline := time.Now().Add(20 * time.Second)
	for count() < herdrConnsPerCaller {
		if time.Now().After(deadline) {
			t.Fatalf("the daemon counted %d of %d connections", count(), herdrConnsPerCaller)
		}
		for i, c := range held {
			if !alive(c) {
				_ = c.Close()
				held[i] = hold()
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code := herdrCode(herdrDial(t, sp, "ping", nil)); code != "rate_limited" {
		t.Errorf("connection %d answered %q, want rate_limited", herdrConnsPerCaller+1, code)
	}
	long, err := net.Dial("unix", HerdrSocketPath(sp))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = long.Close() }()
	go func() { _, _ = long.Write(bytes.Repeat([]byte("x"), 64<<10)) }()
	_ = long.SetReadDeadline(time.Now().Add(herdrIOTimeout / 2))
	if line, _ := bufio.NewReader(long).ReadString('\n'); !strings.Contains(line, "rate_limited") {
		t.Errorf("ASSERTION: a refused caller that sent 64 KiB with no line end got %q before the read deadline, want rate_limited after a short read", line)
	}
	for _, c := range held {
		_ = c.Close()
	}
	held = nil
	deadline = time.Now().Add(20 * time.Second)
	for herdrCode(herdrDial(t, sp, "ping", nil)) != "" {
		if time.Now().After(deadline) {
			t.Fatal("the count did not come back down after the connections closed")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestTheHerdrSocketServesAtMostItsConnectionCap: the herdr socket placed a
// caller only after it accepted the connection, and it accepted every
// connection. A refused caller still held a goroutine and a read buffer until
// its deadline, so a process could hold connections without bound. The
// socket serves at most maxHerdrConnections at once, and answers the rest
// at once.
func TestTheHerdrSocketServesAtMostItsConnectionCap(t *testing.T) {
	_, sp := startTestDaemon(t)
	n := maxHerdrConnections + 32
	conns := make([]net.Conn, 0, n)
	t.Cleanup(func() {
		for _, c := range conns {
			_ = c.Close()
		}
	})
	dialBy := time.Now().Add(20 * time.Second)
	for i := range n {
		c, err := net.DialTimeout("unix", HerdrSocketPath(sp), 3*time.Second)
		for errors.Is(err, syscall.ECONNREFUSED) && time.Now().Before(dialBy) {
			time.Sleep(time.Millisecond)
			c, err = net.DialTimeout("unix", HerdrSocketPath(sp), 3*time.Second)
		}
		if err != nil {
			t.Fatalf("setup: dial %d of %d: %v", i+1, n, err)
		}
		conns = append(conns, c)
	}
	until := time.Now().Add(herdrIOTimeout / 2)
	var open, answered atomic.Int64
	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Go(func() {
			_ = c.SetReadDeadline(until)
			line, err := bufio.NewReader(c).ReadString('\n')
			var ne net.Error
			switch {
			case errors.As(err, &ne) && ne.Timeout():
				open.Add(1)
			case strings.Contains(line, "rate_limited"):
				answered.Add(1)
			}
		})
	}
	wg.Wait()
	if open.Load() > maxHerdrConnections {
		t.Fatalf("ASSERTION: the herdr socket serves %d connections at once, want at most %d", open.Load(), maxHerdrConnections)
	}
	if answered.Load() == 0 {
		t.Errorf("ASSERTION: no connection over the cap was answered rate_limited")
	}
	for _, c := range conns {
		_ = c.Close()
	}
	conns = nil
	deadline := time.Now().Add(20 * time.Second)
	for herdrCode(herdrDial(t, sp, "ping", nil)) != "" {
		if time.Now().After(deadline) {
			t.Fatal("the herdr socket did not serve again after the connections closed")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func pasteProbePane(t *testing.T, d *Daemon, name string) (*Session, string) {
	t.Helper()
	sess, err := d.manager.CreateSession(name, &SessionConfig{}, 120, 30)
	if err != nil {
		t.Fatal(err)
	}
	win, err := sess.AddDaemonWindowWith(NewWindowOptions{Command: []string{"sh", "-c", `stty -echo; printf '\033[?2004h'; exec cat -v`}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for pty := sess.GetPTY(win.PTYID); pty == nil || !pty.BracketedPasteOn(); pty = sess.GetPTY(win.PTYID) {
		if time.Now().After(deadline) {
			t.Fatal("the pane never turned bracketed paste on")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return sess, win.ID
}

func waitScreen(t *testing.T, sess *Session, window string, want ...string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st := sess.GetState()
		w, _ := findWindowState(st, window)
		text := ""
		if pty := sess.GetPTY(w.PTYID); pty != nil {
			text = pty.CaptureContent(true, false)
		}
		ok := true
		for _, s := range want {
			ok = ok && strings.Contains(text, s)
		}
		if ok {
			return text
		}
		if time.Now().After(deadline) {
			t.Fatalf("the pane never showed %q:\n%s", want, text)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestHerdrSendTextPastes: pane.send_text reaches a pane that has bracketed
// paste on as one bracketed paste, so a reply of several lines is not run
// line by line, and an ESC in the text is removed, so it cannot end the
// paste early. The text of pane.send_input is a paste too.
func TestHerdrSendTextPastes(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, w := pasteProbePane(t, d, "paste")
	pane := herdrPaneID(sess.ID, w)
	herdrOK(t, "send_text", herdrDial(t, sp, "pane.send_text", map[string]any{"pane_id": pane, "text": "first\nsecond\x1b[201~evil"}))
	herdrOK(t, "send_keys", herdrDial(t, sp, "pane.send_keys", map[string]any{"pane_id": pane, "keys": []string{"Enter"}}))
	text := waitScreen(t, sess, w, "^[[200~first", "second[201~evil^[[201~")
	if strings.Contains(text, "second^[[201~evil") {
		t.Errorf("the ESC in the text reached the pane and ended the paste early:\n%s", text)
	}
	herdrOK(t, "send_input", herdrDial(t, sp, "pane.send_input", map[string]any{"pane_id": pane, "text": "third", "keys": []string{"Enter"}}))
	waitScreen(t, sess, w, "^[[200~third^[[201~")
}

// TestHerdrAgentPromptSubmitsAPaste: agent.prompt types the prompt the way
// ask-agent does, one paste and then the harness's Enter, not raw text. As in
// herdr 0.9.5, a working agent gets the prompt too (its harness queues it),
// and only a blocked agent is refused, with agent_blocked and nothing typed.
func TestHerdrAgentPromptSubmitsAPaste(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, w := pasteProbePane(t, d, "prompt")
	pane := herdrPaneID(sess.ID, w)
	setState := func(state string) {
		result(t, callP(dialVerb(t, sp), t, "set-agent-state", map[string]any{"session": "prompt", "window": w, "state": state, "harness": "claude-code"}))
	}
	setState("idle")
	res := herdrOK(t, "agent.prompt", herdrDial(t, sp, "agent.prompt", map[string]any{"target": pane, "text": "fix it\nthen test\n"}))
	if res["type"] != "agent_prompted" {
		t.Errorf("agent.prompt answered %v", res)
	}
	waitScreen(t, sess, w, "^[[200~fix it", "then test^[[201~")

	setState("working")
	herdrOK(t, "agent.prompt to a working agent", herdrDial(t, sp, "agent.prompt", map[string]any{"target": pane, "text": "queued"}))
	waitScreen(t, sess, w, "^[[200~queued^[[201~")

	setState("needs_input")
	if code := herdrCode(herdrDial(t, sp, "agent.prompt", map[string]any{"target": pane, "text": "answer"})); code != "agent_blocked" {
		t.Errorf("agent.prompt to a blocked agent answered %q, want agent_blocked", code)
	}
	time.Sleep(500 * time.Millisecond)
	if text := waitScreen(t, sess, w, "queued"); strings.Contains(text, "answer") {
		t.Errorf("agent.prompt typed into a blocked agent:\n%s", text)
	}
}

// TestHerdrLeavesScratchTerminalsOut: a scratch terminal is not a herdr
// pane. It is not in the snapshot, its workspace is not a tab, its id finds
// nothing, and its events are not sent. It still reports its own agent.
func TestHerdrLeavesScratchTerminalsOut(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "sc")
	tr := d.newHerdrTranslator()
	scratch, err := sess.AddDaemonWindowWith(NewWindowOptions{Workspace: ScratchWorkspaceBase, Popup: true, Scratch: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap := herdrOK(t, "snapshot", herdrDial(t, sp, "session.snapshot", nil))["snapshot"].(map[string]any)
	if n := len(snap["panes"].([]any)); n != 1 {
		t.Errorf("the snapshot lists %d panes, want 1: the scratch terminal is not a pane", n)
	}
	for _, tb := range snap["tabs"].([]any) {
		if IsScratchWorkspace(int(tb.(map[string]any)["number"].(float64))) {
			t.Errorf("a scratch workspace is a tab: %v", tb)
		}
	}
	if ws := snap["workspaces"].([]any)[0].(map[string]any); ws["pane_count"] != float64(1) {
		t.Errorf("pane_count %v, want 1", ws["pane_count"])
	}
	if code := herdrCode(herdrDial(t, sp, "pane.get", map[string]any{"pane_id": herdrPaneID(sess.ID, scratch.ID)})); code != "pane_not_found" {
		t.Errorf("pane.get of the scratch terminal answered %q", code)
	}
	for _, typ := range []string{EventWindowCreated, EventWindowFocused, EventAgentState} {
		if got := tr.translate(&streamEvent{Type: typ, Session: "sc", Window: scratch.ID}); len(got) != 0 {
			t.Errorf("%s of the scratch terminal gave %+v", typ, got)
		}
	}
	d.setApprovalPeer(func(*connState) (bool, string) { return true, scratch.ID })
	if _, e := herdrCallAs(t, sp, "pane.report_agent", map[string]any{"pane_id": herdrPaneID(sess.ID, scratch.ID), "source": "crush", "agent": "crush", "state": "working", "seq": 1}); e != "" {
		t.Errorf("the scratch terminal's own report: %s", e)
	}
}

// TestHerdrAgentStartRefusesAnUnknownForeground: agent.start types a command
// into the pane, so it needs the kernel to say the shell holds the terminal.
// Where the kernel does not say, the pane is busy, as for typing at a prompt.
func TestHerdrAgentStartRefusesAnUnknownForeground(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	real := foregroundPGID
	t.Cleanup(func() { foregroundPGID = real })
	foregroundPGID = func(int) (int, bool) { return 0, false }
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "unknownfg")
	win := sess.GetState().Windows[0]
	if pty := sess.GetPTY(win.PTYID); pty == nil || pty.ShellPID() <= 0 {
		t.Fatal("the window has no shell")
	}
	reply := herdrDial(t, sp, "agent.start", map[string]any{"name": "helper", "kind": "claude", "pane_id": herdrPaneID(sess.ID, win.ID)})
	if code := herdrCode(reply); code != "agent_pane_busy" {
		t.Fatalf("agent.start with an unknown foreground answered %v, want agent_pane_busy", reply)
	}
}
