package session

import (
	"os"
	"testing"
)

func agyInfo(pid int, exe string, argv ...string) foregroundInfo {
	return foregroundInfo{comm: "agy", argv: append([]string{"agy"}, argv...), exe: exe, pid: pid, shellPID: pid + 1}
}

// TestAReplacedProgramKeepsItsAgent: the program file of a live agent moves to
// a name that no rule knows. The process is the same one, so the pane keeps its
// agent, its state and its harness for as long as the process runs.
//
// Negative control: with keptIdentities.find always false, the pane is no agent
// after agentDetectMissLimit scans.
func TestAReplacedProgramKeepsItsAgent(t *testing.T) {
	sess, winID := bareSessionWithWindow(t)
	ptyID := ptyIDOfWindow(t, sess, winID)
	m := newAgentMatcher(nil)
	scan := func(info foregroundInfo) {
		sess.applyAgentDetection(fakeResolver(map[string]fakeProc{ptyID: {info, true}}), m.identifyDetail)
	}
	pid := os.Getpid()
	scan(agyInfo(pid, "/home/u/.local/bin/agy"))
	for range agentDetectMissLimit + 2 {
		scan(agyInfo(pid, "/home/u/.cache/agy-update/previous"))
	}
	w, _ := findWindowState(sess.GetState(), winID)
	if w.AgentHarness != "antigravity" || w.AgentState == AgentStateNone {
		t.Errorf("the pane has harness %q and state %s after its program file moved", w.AgentHarness, w.AgentState.Name())
	}
}

// TestAnotherProcessTakesNoKeptAgent: only the process that was seen as the
// agent keeps the name. A process with other arguments, or one that no scan saw
// as the agent, does not get it.
//
// Negative control: with keptIdentity.same always true, the process that runs
// another command is still the agent.
func TestAnotherProcessTakesNoKeptAgent(t *testing.T) {
	const moved = "/home/u/.cache/agy-update/previous"
	pid := os.Getpid()
	for _, tc := range []struct {
		name string
		info foregroundInfo
	}{
		{"other arguments", agyInfo(pid, moved, "build")},
		{"another program", foregroundInfo{comm: "vim", argv: []string{"vim"}, exe: "/usr/bin/vim", pid: pid}},
		{"another process", agyInfo(os.Getppid(), moved)},
	} {
		m := newAgentMatcher(nil)
		if _, ok := m.identifyDetail(agyInfo(pid, "/home/u/.local/bin/agy")); !ok {
			t.Fatal("the agent is not identified")
		}
		if d, ok := m.identifyDetail(tc.info); ok {
			t.Errorf("%s: identified as %q", tc.name, d.harness)
		}
	}
	if d, ok := newAgentMatcher(nil).identifyDetail(agyInfo(pid, moved)); ok {
		t.Errorf("a program in an unknown place that no scan saw before: identified as %q", d.harness)
	}
}

// TestReusedPIDDoesNotKeepOldAgent: when a kept process exits and its PID is
// reused (a different start time), keptIdentities drops the stale entry.
func TestReusedPIDDoesNotKeepOldAgent(t *testing.T) {
	const moved = "/home/u/.cache/agy-update/previous"
	pid := os.Getpid()
	m := newAgentMatcher(nil)
	if _, ok := m.identifyDetail(agyInfo(pid, "/home/u/.local/bin/agy")); !ok {
		t.Fatal("the agent is not identified")
	}
	m.kept.mu.Lock()
	was := m.kept.byID[pid]
	was.start--
	m.kept.byID[pid] = was
	m.kept.mu.Unlock()
	if d, ok := m.identifyDetail(agyInfo(pid, moved)); ok {
		t.Errorf("reused PID with different start time kept %q", d.harness)
	}
}

// TestShellStartingADifferentAgentUpdatesThePane: a shell exits claude-code and
// starts codex in the same pane between two detection scans. The pane must take
// the new harness rather than stay stuck on the first one.
//
// Negative control: before detectionPass updated non-empty AgentHarness values,
// the pane stayed claude-code.
func TestShellStartingADifferentAgentUpdatesThePane(t *testing.T) {
	sess, winID := bareSessionWithWindow(t)
	ptyID := ptyIDOfWindow(t, sess, winID)
	m := newAgentMatcher(nil)
	scan := func(info foregroundInfo) {
		sess.applyAgentDetection(fakeResolver(map[string]fakeProc{ptyID: {info, true}}), m.identifyDetail)
	}
	claude := foregroundInfo{comm: "claude", argv: []string{"claude"}, exe: "/usr/local/bin/claude", pid: 4001, shellPID: 4000}
	codex := foregroundInfo{comm: "codex", argv: []string{"codex"}, exe: "/usr/local/bin/codex", pid: 4002, shellPID: 4000}

	scan(claude)
	w, _ := findWindowState(sess.GetState(), winID)
	if w.AgentHarness != "claude-code" {
		t.Fatalf("first scan harness = %q, want claude-code", w.AgentHarness)
	}
	scan(codex)
	w, _ = findWindowState(sess.GetState(), winID)
	if w.AgentHarness != "codex" {
		t.Errorf("second scan harness = %q, want codex", w.AgentHarness)
	}
}

// A child can take the foreground for one scan, then give it back to the
// parent. Use the test process and its parent for real kernel lineage.
func TestForegroundChildKeepsParentAgent(t *testing.T) {
	parent, child := os.Getppid(), os.Getpid()
	if parent <= 1 {
		t.Skip("no parent process to sample")
	}
	sess, winID := bareSessionWithWindow(t)
	ptyID := ptyIDOfWindow(t, sess, winID)
	matcher := newAgentMatcher(nil)
	scan := func(name string, pid int) WindowState {
		info := foregroundInfo{comm: name, argv: []string{name}, pid: pid, shellPID: 1}
		sess.applyAgentDetection(fakeResolver(map[string]fakeProc{ptyID: {info, true}}), matcher.identifyKept)
		w, _ := findWindowState(sess.GetState(), winID)
		return w
	}
	first := scan("claude", parent)
	if first.AgentFlags == nil || first.AgentFlags.Start == 0 {
		t.Skip("no process start time")
	}
	sess.stateMu.Lock()
	sess.state.Windows[0].AgentMessage = "waiting on the build"
	sess.stateMu.Unlock()
	check := func(w WindowState) {
		t.Helper()
		if w.AgentHarness != "claude-code" || w.AgentMessage != "waiting on the build" || w.AgentFlags == nil || w.AgentFlags.PID != parent {
			t.Errorf("harness %q, message %q, flags %+v", w.AgentHarness, w.AgentMessage, w.AgentFlags)
		}
	}
	check(scan("claude", child))
	check(scan("codex", child))
	check(scan("claude", parent))
}
