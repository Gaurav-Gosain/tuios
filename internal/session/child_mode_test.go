package session

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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
