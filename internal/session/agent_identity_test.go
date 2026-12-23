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
