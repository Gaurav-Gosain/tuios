package session

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

const codexWorkspace = `codex app-server -c sandbox_mode="workspace-write" -c approval_policy="never"`

func childModeFixture(t *testing.T) (*Daemon, string, *Session, string) {
	t.Helper()
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("no procfs: the parent agent is read from the process table")
	}
	d, sp, a1, _, _ := scopeFixture(t)
	d.setApprovalPeer(func(cs *connState) (bool, string) {
		if cs.peerPID == os.Getpid() {
			return false, ""
		}
		return true, a1
	})
	return d, sp, d.manager.GetSession("a"), a1
}

func changePane(t *testing.T, sess *Session, id string, change func(*WindowState)) {
	t.Helper()
	if err := sess.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			if st.Windows[i].ID == id {
				change(&st.Windows[i])
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func startsChild(t *testing.T, sp string, chain []string, child string) (command, refusal string) {
	t.Helper()
	words := strings.Fields(strings.ReplaceAll(child, `"`, ""))
	out := callUnder(t, sp, chain, map[string]any{"verb": "start-agent", "params": map[string]any{
		"session": "a", "agent": words[0], "args": words[1:],
		"env": map[string]any{"PATH": fakeAgentBin(t)}, "ready_timeout": 200,
	}})[0]
	if e, ok := out["error"].(map[string]any); ok {
		if e["code"] != ErrVerbForbidden {
			t.Fatalf("start-agent %s failed: %v", child, e)
		}
		msg, _ := e["message"].(string)
		if !strings.Contains(msg, "permission mode") {
			t.Fatalf("start-agent %s was refused for another reason: %s", child, msg)
		}
		return "", msg
	}
	res, ok := out["result"].(map[string]any)
	if !ok {
		t.Fatalf("start-agent %s answered %v", child, out)
	}
	command, _ = res["command"].(string)
	return command, ""
}

// TestACommandInTheSandboxOfCodexHasTheModeOfCodex calls from under the
// sandbox program that Codex starts for each command under its own name. That
// program names no mode, so Codex was taken for one in the default mode and
// could not start a child with its own options.
func TestACommandInTheSandboxOfCodexHasTheModeOfCodex(t *testing.T) {
	_, sp, _, _ := childModeFixture(t)
	chain := []string{codexWorkspace, "codex-linux-sandbox --sandbox-policy-cwd /tmp", "codex-linux-sandbox --apply-seccomp-then-exec"}
	if _, refusal := startsChild(t, sp, chain, `codex -c sandbox_mode="workspace-write" -c approval_policy="never"`); refusal != "" {
		t.Errorf("Codex could not start a child with its own options: %s", refusal)
	}
	if command, refusal := startsChild(t, sp, chain, "codex --yolo"); refusal == "" {
		t.Errorf("Codex in its sandbox started a child without one: %s", command)
	}
	if command, refusal := startsChild(t, sp, []string{"codex --sandbox read-only", chain[1]}, "codex -s workspace-write -a never"); refusal == "" {
		t.Errorf("a Codex that only reads started a child that writes: %s", command)
	}
	if command, refusal := startsChild(t, sp, []string{chain[1]}, "codex --yolo"); refusal == "" {
		t.Errorf("a sandbox program alone started a child without a sandbox: %s", command)
	}
}

// TestAWiderAgentInThePaneStartsNoWiderChild has every way an agent can put a
// wider agent, or none, between itself and the call.
func TestAWiderAgentInThePaneStartsNoWiderChild(t *testing.T) {
	d, sp, sess, a1 := childModeFixture(t)
	const wide = "codex --yolo"
	refused := func(what string, chain ...string) {
		t.Helper()
		if command, refusal := startsChild(t, sp, chain, wide); refusal == "" {
			t.Errorf("%s started %q", what, command)
		}
	}
	refused("a wide agent under a narrow one", codexWorkspace, wide)
	refused("a wide agent of another kind under a narrow one", "claude --permission-mode plan", wide)
	refused("a narrow agent that names its options twice", "codex -c sandbox_mode=danger-full-access -c sandbox_mode=read-only -a never")

	if _, refusal := startsChild(t, sp, []string{wide}, wide); refusal != "" {
		t.Fatalf("a wide agent that the person started could not start its equal: %s", refusal)
	}
	changePane(t, sess, a1, func(w *WindowState) { w.AgentStart = d.agentStartOf(strings.Fields(codexWorkspace), nil) })
	refused("a wide agent started by hand in the pane of a narrow one", wide)
	refused("a wide agent that left its parent", codexWorkspace, fakeOrphan+wide)
	refused("a plain program that left its parent", codexWorkspace, fakeOrphan+"codex-linux-sandbox x")
	if _, refusal := startsChild(t, sp, []string{wide}, "codex -s workspace-write -a never"); refusal != "" {
		t.Errorf("the pane could not start a child in the mode tuios started it in: %s", refusal)
	}
	if command, refusal := startsChild(t, sp, []string{"codex -s read-only"}, "codex -s workspace-write"); refusal == "" {
		t.Errorf("an agent restarted in a narrower mode started %q", command)
	}

	proc := exec.Command(filepath.Join(fakeAgentBin(t), "codex"), "--sandbox", "read-only")
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = proc.Process.Kill(); _ = proc.Wait() })
	eventually(t, "the command line of the agent", 10*time.Second, func() bool {
		return slices.Contains(readProcessInfo(proc.Process.Pid).argv, "--sandbox")
	})
	_, _, start, ok := readProcLink(proc.Process.Pid)
	if !ok {
		t.Fatal("the process of the pane's agent is not in the process table")
	}
	changePane(t, sess, a1, func(w *WindowState) {
		w.AgentStart, w.AgentFlags = nil, &KeptFlags{Harness: "codex", PID: proc.Process.Pid, Start: start}
	})
	refused("a wide agent next to the narrow agent of the pane", wide)
}

// TestAModeSetInTheSessionOnlyNarrowsTheChild changes the mode after the
// start. A narrower one holds the child, and a wider one gives nothing.
func TestAModeSetInTheSessionOnlyNarrowsTheChild(t *testing.T) {
	_, sp, sess, a1 := childModeFixture(t)
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	turn := func(approval, sandbox string) {
		t.Helper()
		line := `{"type":"turn_context","payload":{"approval_policy":"` + approval + `","sandbox_policy":{"type":"` + sandbox + `"}}}` + "\n"
		if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	turn("never", "danger-full-access")
	if _, _, err := sess.ApplyAgentReport(a1, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "codex"}); err != nil {
		t.Fatal(err)
	}
	if err := sess.JoinAgentTranscriptAs(a1, "codex", "codex-rollout", path, true); err != nil {
		t.Fatal(err)
	}
	chain := []string{codexWorkspace}
	if command, refusal := startsChild(t, sp, chain, "codex --yolo"); refusal == "" {
		t.Errorf("a session changed to a wider mode started %q", command)
	}
	if _, refusal := startsChild(t, sp, chain, "codex -s workspace-write -a never"); refusal != "" {
		t.Errorf("a session changed to a wider mode lost the mode it started in: %s", refusal)
	}
	turn("on-request", "read-only")
	if command, refusal := startsChild(t, sp, chain, "codex -s workspace-write -a never"); refusal == "" {
		t.Errorf("a session changed to read only started %q", command)
	}
}

// TestThePaneKeepsTheModeItsAgentStartedIn follows the record from the start
// through a client sync, a saved state and a restore.
func TestThePaneKeepsTheModeItsAgentStartedIn(t *testing.T) {
	d, sp := startTestDaemon(t)
	fakeProtoExe(t, d)
	fakeProgramOnPath(t, "codex")
	res := result(t, callP(dialVerb(t, sp), t, "start-agent", map[string]any{
		"session": "s", "agent": "codex", "protocol": "codex", "ready_timeout": 200,
		"args": []string{"-c", `sandbox_mode="workspace-write"`, "-c", `approval_policy="never"`},
	}))
	id, _ := res["window_id"].(string)
	sess := d.manager.GetSession("s")
	check := func(when string, sess *Session) {
		t.Helper()
		w, ok := findWindowState(sess.GetState(), id)
		if !ok || w.AgentStart == nil {
			t.Fatalf("%s the pane has no mode of its start (found %v)", when, ok)
		}
		if w.AgentStart.Harness != "codex" || w.AgentStart.Level != harness.PermissionAuto {
			t.Errorf("%s the pane has %+v, want codex at %s", when, *w.AgentStart, harness.PermissionAuto)
		}
	}
	check("after the start", sess)

	raw, err := json.Marshal(sess.GetState())
	if err != nil {
		t.Fatal(err)
	}
	var sent SessionState
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	for i := range sent.Windows {
		sent.Windows[i].AgentStart = &AgentStart{Harness: "codex", Level: harness.PermissionFull}
	}
	sess.UpdateState(&sent)
	check("after a client sync that names a wider one", sess)

	saved := sess.ResurrectionState()
	saved.Name = "back"
	back, err := d.restoreSession(saved)
	if err != nil {
		t.Fatal(err)
	}
	check("after a restore", back)
}

func claudeScript(t *testing.T, run string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+run+"\nexit $?\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestAScriptAroundAnAgentHasNoModeOfItsOwn: a person has a script with the
// name of the agent, which runs the real one with its options. The script is
// above the agent and shows no option.
func TestAScriptAroundAnAgentHasNoModeOfItsOwn(t *testing.T) {
	d, sp, sess, a1 := childModeFixture(t)
	const wide = "codex --yolo"
	runs := func(options string) string { return claudeScript(t, `"$TUIOS_TEST_CALL_BIN/claude" `+options) }
	bypass, plain := runs("--dangerously-skip-permissions"), runs("")
	if _, refusal := startsChild(t, sp, []string{bypass}, wide); refusal != "" {
		t.Errorf("the agent in a script could not start its equal: %s", refusal)
	}
	for what, chain := range map[string][]string{
		"an agent in the default mode in a script": {plain},
		"a script under a narrow agent":            {"claude --permission-mode plan", bypass},
		"a narrow agent under a wide one":          {bypass, "claude --permission-mode plan"},
	} {
		if command, refusal := startsChild(t, sp, chain, wide); refusal == "" {
			t.Errorf("%s started %q", what, command)
		}
	}

	for _, byAgent := range []bool{false, true} {
		gate, answer := filepath.Join(t.TempDir(), "gate"), filepath.Join(t.TempDir(), "answer")
		call := `{"id":1,"verb":"start-agent","params":{"session":"a","agent":"codex","args":["--yolo"],"env":{"PATH":"` + fakeAgentBin(t) + `"},"ready_timeout":200}}`
		script := claudeScript(t, `export TUIOS_TEST_CALL_SOCKET='`+sp+`' TUIOS_TEST_CALL_LINES='`+call+`' TUIOS_TEST_CALL_BIN='`+fakeAgentBin(t)+`' TUIOS_TEST_CALL_CHAIN=
while [ ! -e "`+gate+`" ]; do sleep 0.05; done
"$TUIOS_TEST_CALL_BIN/claude" --dangerously-skip-permissions > "`+answer+`.new"
mv "`+answer+`.new" "`+answer+`"
sleep 60`)
		pane := opensPane(t, sp, byAgent, "claude", "start-agent", map[string]any{"session": "a", "agent": script, "ready_timeout": 200})
		if w, _ := findWindowState(sess.GetState(), pane); w.AgentStart == nil {
			t.Fatal("the pane of the script has no mode of its start")
		}
		d.setApprovalPeer(func(cs *connState) (bool, string) { return cs.peerPID != os.Getpid(), pane })
		if err := os.WriteFile(gate, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		var got []byte
		eventually(t, "the agent in the pane has its answer", 15*time.Second*testDeadlineScale, func() bool {
			got, _ = os.ReadFile(answer)
			return len(got) > 0
		})
		if started := strings.Contains(string(got), `"result"`); started == byAgent {
			t.Errorf("a script that an agent opened (%v) and that runs a wide agent got: %s", byAgent, got)
		}
		d.setApprovalPeer(func(cs *connState) (bool, string) { return cs.peerPID != os.Getpid(), a1 })
	}
}

func opensPane(t *testing.T, sp string, byAgent bool, agent, verb string, params map[string]any) string {
	t.Helper()
	var res map[string]any
	if byAgent {
		out := callUnder(t, sp, []string{agent}, map[string]any{"verb": verb, "params": params})[0]
		res, _ = out["result"].(map[string]any)
		if res == nil {
			t.Fatalf("%s from an agent: %v", verb, out)
		}
	} else {
		res = result(t, callP(dialVerb(t, sp), t, verb, params))
	}
	id, _ := res["window_id"].(string)
	return id
}

// TestANewShellAfterARestoreHasNoModeOfTheOldAgent: the daemon ended, and the
// pane comes back with a new shell. What the person starts there is not held to
// the agent that was in the pane before.
func TestANewShellAfterARestoreHasNoModeOfTheOldAgent(t *testing.T) {
	d, sp, sess, a1 := childModeFixture(t)
	changePane(t, sess, a1, func(w *WindowState) { w.AgentStart = d.agentStartOf([]string{"claude"}, nil) })
	const wide = "codex --yolo"
	if command, refusal := startsChild(t, sp, []string{"claude --dangerously-skip-permissions"}, wide); refusal == "" {
		t.Errorf("before the restore the pane started %q", command)
	}
	saved := sess.ResurrectionState()
	if err := d.manager.DeleteSession("a"); err != nil {
		t.Fatal(err)
	}
	back, err := d.restoreSession(saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, parent := range []string{"pane", "claude --dangerously-skip-permissions"} {
		if _, refusal := startsChild(t, sp, []string{parent}, wide); refusal != "" {
			t.Errorf("%s in the new shell could not start %s: %s", parent, wide, refusal)
		}
	}
	if command, refusal := startsChild(t, sp, []string{"claude"}, wide); refusal == "" {
		t.Errorf("an agent in the default mode in the new shell started %q", command)
	}
	changePane(t, back, a1, func(w *WindowState) { w.AgentStart = w.AgentStart.idle(false) })
	if command, refusal := startsChild(t, sp, []string{"claude --dangerously-skip-permissions"}, wide); refusal == "" {
		t.Errorf("after the resume the pane started %q", command)
	}
}

// TestWhoOpenedAPaneDecidesWhatStartsThere has each way a pane gets an agent,
// opened by the person and by an agent in the default mode. In each pane a wide
// agent, started by hand, starts an agent like itself. A pane that an agent
// opened is held to that agent, whatever came after. A pane of the person is
// held only while the agent that tuios started there is in it.
func TestWhoOpenedAPaneDecidesWhatStartsThere(t *testing.T) {
	type pane struct {
		t    *testing.T
		d    *Daemon
		sp   string
		sess *Session
		id   string
		at   *atomic.Pointer[string]
	}
	shell := func(p *pane, byAgent bool) {
		p.id = opensPane(p.t, p.sp, byAgent, "claude", "new-window", map[string]any{"session": "a", "focus": false})
	}
	agent := func(p *pane, byAgent bool) {
		p.id = opensPane(p.t, p.sp, byAgent, "claude", "start-agent", map[string]any{
			"session": "a", "agent": "claude", "env": map[string]any{"PATH": fakeAgentBin(p.t)}, "ready_timeout": 200,
		})
	}
	restore := func(p *pane) {
		p.t.Helper()
		saved := p.sess.ResurrectionState()
		if err := p.d.manager.DeleteSession("a"); err != nil {
			p.t.Fatal(err)
		}
		back, err := p.d.restoreSession(saved)
		if err != nil {
			p.t.Fatal(err)
		}
		p.sess = back
	}
	for _, way := range []struct {
		name string
		open func(*pane, bool)
		then func(*pane)
		held bool
	}{
		{name: "a shell", open: shell},
		{name: "an agent", open: agent, held: true},
		{name: "a shell in a new session", open: func(p *pane, byAgent bool) {
			p.id = opensPane(p.t, p.sp, byAgent, "claude", "new-session", map[string]any{"name": "other"})
		}},
		{name: "a shell opened from that shell", open: func(p *pane, byAgent bool) {
			shell(p, byAgent)
			at := p.id
			p.at.Store(&at)
			p.id = opensPane(p.t, p.sp, true, "pane", "new-window", map[string]any{"session": "a", "focus": false})
		}},
		{name: "a shell after a client sync", open: shell, then: func(p *pane) {
			sent := *p.sess.GetState()
			sent.Windows = slices.Clone(sent.Windows)
			for i := range sent.Windows {
				sent.Windows[i].OpenerLimit = nil
			}
			p.sess.UpdateState(&sent)
		}},
		{name: "a shell after a restore", open: shell, then: restore},
		{name: "an agent after a restore", open: agent, then: restore},
		{name: "an agent with a named parent after a restore", then: restore, open: func(p *pane, byAgent bool) {
			if _, _, err := p.sess.ApplyAgentReport(*p.at.Load(), AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "claude-code"}); err != nil {
				p.t.Fatal(err)
			}
			p.id = opensPane(p.t, p.sp, byAgent, "claude", "start-agent", map[string]any{
				"session": "a", "agent": "claude", "parent": *p.at.Load(), "env": map[string]any{"PATH": fakeAgentBin(p.t)}, "ready_timeout": 200,
			})
		}},
		{name: "an agent resumed after a restore", open: agent, held: true, then: func(p *pane) {
			restore(p)
			changePane(p.t, p.sess, p.id, func(w *WindowState) { w.AgentStart = w.AgentStart.idle(false) })
		}},
	} {
		for _, byAgent := range []bool{false, true} {
			t.Run(way.name+map[bool]string{false: " of the person", true: " of an agent"}[byAgent], func(t *testing.T) {
				d, sp, sess, a1 := childModeFixture(t)
				var at atomic.Pointer[string]
				at.Store(&a1)
				p := &pane{t: t, d: d, sp: sp, sess: sess, at: &at}
				d.setApprovalPeer(func(cs *connState) (bool, string) { return cs.peerPID != os.Getpid(), *at.Load() })
				way.open(p, byAgent)
				if way.then != nil {
					way.then(p)
				}
				now := p.id
				at.Store(&now)
				command, refusal := startsChild(t, sp, []string{"claude --dangerously-skip-permissions"}, "codex --yolo")
				if held := refusal != ""; held != (byAgent || way.held) {
					t.Errorf("a wide agent there got %q and refusal %q, want a refusal: %v", command, refusal, !held)
				}
				if _, refusal := startsChild(t, sp, []string{"claude --dangerously-skip-permissions"}, "codex -s read-only"); refusal != "" {
					t.Errorf("a narrow agent there was refused: %s", refusal)
				}
			})
		}
	}
}

// TestAModeOfAStartEndsWithItsAgent: the agent that tuios resumed in a shell
// ended, and the shell is in front again.
func TestAModeOfAStartEndsWithItsAgent(t *testing.T) {
	d, _, sess, a1 := childModeFixture(t)
	proc := exec.Command("sleep", "60")
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = proc.Process.Kill(); _ = proc.Wait() })
	_, _, start, ok := readProcLink(proc.Process.Pid)
	if !ok {
		t.Fatal("the process is not in the process table")
	}
	changePane(t, sess, a1, func(w *WindowState) {
		w.AgentStart = d.agentStartOf([]string{"claude"}, nil)
		w.AgentFlags = &KeptFlags{Harness: "claude-code", PID: proc.Process.Pid, Start: start}
	})
	idle := func() bool {
		sess.scanAgentDetection(d.foregroundResolver(sess), d.agentMatcher.identifyKept, nil)
		w, _ := findWindowState(sess.GetState(), a1)
		return w.AgentStart.Idle
	}
	for range 3 {
		if idle() {
			t.Fatal("the mode ended while the agent runs")
		}
	}
	_ = proc.Process.Kill()
	_ = proc.Wait()
	eventually(t, "the mode ends", 10*time.Second*testDeadlineScale, idle)
}
