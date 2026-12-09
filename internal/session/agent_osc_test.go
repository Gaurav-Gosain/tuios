package session

import (
	"fmt"
	"os"
	"testing"
	"time"

	"tuios.dev/vt"
)

func agentPaneWithWindow(t *testing.T) (*Session, string) {
	t.Helper()
	sess, id := bareSessionWithWindow(t)
	attributeHarness(t, sess, id, "claude-code")
	return sess, id
}

func attributeHarness(t *testing.T, sess *Session, windowID, harnessID string) {
	t.Helper()
	err := sess.mutateState(func(st *SessionState) error {
		for i := range st.Windows {
			if st.Windows[i].ID == windowID {
				st.Windows[i].AgentHarness = harnessID
				sess.setAgentHarnessPID(windowID, os.Getpid(), true, false)
				return nil
			}
		}
		return fmt.Errorf("window %s not found", windowID)
	})
	if err != nil {
		t.Fatalf("attribute harness: %v", err)
	}
}

// TestAgentProgressDrivesState proves an OSC 9;4 report moves an agent's pane
// through working, needs_input and idle, which is the whole point of reading
// the sequence: it is a state feed the harness emits about itself.
func TestAgentProgressDrivesState(t *testing.T) {
	sess, id := agentPaneWithWindow(t)
	now := time.Now()

	sess.applyAgentProgressAt(id, vt.ProgressIndeterminate, now)
	if got := agentStateOf(t, sess, id); got != AgentStateWorking {
		t.Fatalf("state after an indeterminate progress report = %q, want working", got)
	}

	sess.applyAgentProgressAt(id, vt.ProgressWarning, now)
	if got := agentStateOf(t, sess, id); got != AgentStateNeedsInput {
		t.Fatalf("state after a warning progress report = %q, want needs_input", got)
	}

	sess.applyAgentProgressAt(id, vt.ProgressClear, now)
	sess.applyAgentProgressAt(id, vt.ProgressClear, now.Add(agentHoldWindow+time.Millisecond))
	if got := agentStateOf(t, sess, id); got != AgentStateIdle {
		t.Fatalf("state after a cleared progress report = %q, want idle", got)
	}
	if sess.agentClaimFor(id).promptHold != 0 {
		t.Fatal("OSC 9;4 clear after warning latched promptHold")
	}

	sess.applyAgentProgressAt(id, vt.ProgressWarning, now.Add(2*agentHoldWindow))
	sess.applyAgentProgressAt(id, vt.ProgressClear, now.Add(2*agentHoldWindow))
	if n := sess.settleAgentHolds(now.Add(4 * agentHoldWindow)); n != 1 {
		t.Fatalf("settled %d holds, want 1", n)
	}
	if got := agentStateOf(t, sess, id); got != AgentStateIdle {
		t.Fatalf("state after settled clear = %q, want idle", got)
	}
	if sess.agentClaimFor(id).promptHold != 0 {
		t.Fatal("settled OSC 9;4 clear after warning latched promptHold")
	}

	sess.applyAgentProgressAt(id, vt.ProgressState(9), now)
	if got := agentStateOf(t, sess, id); got != AgentStateIdle {
		t.Fatalf("state after an unknown progress state = %q, want idle (unchanged)", got)
	}
}

// TestAgentProgressOutranksDetectorAndYieldsToReport pins the sequence's place in
// the ranking: it takes a pane the foreground-process detector claimed, and it
// cannot touch one the harness is reporting for itself.
func TestAgentProgressOutranksDetectorAndYieldsToReport(t *testing.T) {
	sess, id := bareSessionWithWindow(t)
	ptyID := ptyIDOfWindow(t, sess, id)
	agent := newAgentMatcher(nil)
	running := fakeResolver(map[string]fakeProc{ptyID: {foregroundInfo{comm: "claude", argv: []string{"claude"}}, true}})

	if n := sess.applyAgentDetection(running, agent.identifyDetail); n != 1 {
		t.Fatalf("promotion changed %d windows, want 1", n)
	}
	sess.applyAgentProgress(id, vt.ProgressWarning)
	if got := agentStateOf(t, sess, id); got != AgentStateNeedsInput {
		t.Fatalf("progress over a detected pane = %q, want needs_input", got)
	}

	if err := sess.SetDaemonWindowAgentState(id, AgentStateDone, "finished"); err != nil {
		t.Fatalf("SetDaemonWindowAgentState: %v", err)
	}
	sess.applyAgentProgress(id, vt.ProgressIndeterminate)
	if got := agentStateOf(t, sess, id); got != AgentStateDone {
		t.Fatalf("progress over a reported pane = %q, want done (unchanged)", got)
	}
}

// TestPlainPaneProgressIsNotAnAgent is the regression test for a progress bar
// making an agent out of a shell. A package manager or a build tool that draws
// its bar with OSC 9;4 turned a plain pane into an agent: a state mark on the
// rail, a silence timer, and an Inbox entry when the bar went to its warning
// state. The sequence says a program is busy, not that an agent is there.
func TestPlainPaneProgressIsNotAnAgent(t *testing.T) {
	sess, id := bareSessionWithWindow(t)
	now := time.Now()
	for _, state := range []vt.ProgressState{
		vt.ProgressIndeterminate, vt.ProgressNormal, vt.ProgressWarning, vt.ProgressError, vt.ProgressClear,
	} {
		sess.applyAgentProgressAt(id, state, now)
		if got := agentStateOf(t, sess, id); got != AgentStateNone {
			t.Fatalf("a plain pane after progress state %d has agent state %q, want none", state, got)
		}
	}
	if n := sess.settleAgentHolds(now.Add(time.Hour)); n != 0 {
		t.Fatalf("settle published %d states for a plain pane, want 0", n)
	}
	if got := agentStateOf(t, sess, id); got != AgentStateNone {
		t.Fatalf("a plain pane after settling has agent state %q, want none", got)
	}
}

// TestPlainPaneProgressReachesNoInbox runs the same case through the daemon,
// the way a pane's output reaches it: the emulator parks the report and the
// output handler applies it. A plain pane gets no agent state and nothing in
// the Inbox, while the same report on a pane attributed to a harness still
// reaches both, so the gate is about the pane and not about the sequence.
func TestPlainPaneProgressReachesNoInbox(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, plain, agent := quietTwoWindowSession(t, d, "bars")
	c := dialVerb(t, sp)
	attributeHarness(t, sess, agent, "claude-code")

	feedProgress := func(windowID string) {
		t.Helper()
		ptyID := ptyIDOfWindow(t, sess, windowID)
		pty := sess.GetPTY(ptyID)
		feedVT(t, pty, "\x1b]9;4;4;30\x07")
		state, ok := pty.takeAgentProgress()
		if !ok {
			t.Fatal("the emulator parked no progress report")
		}
		sess.applyPaneProgress(ptyID, windowID, state, d.agentMatcher.registry)
	}

	feedProgress(plain)
	feedProgress(agent)

	items := waitAttention(t, c, "the attributed pane's warning", hasItemFor(agent))
	for _, it := range items {
		if it["window"] == plain {
			t.Fatalf("a plain pane's progress bar put %v in the Inbox", it)
		}
	}
	if got := agentStateOf(t, sess, plain); got != AgentStateNone {
		t.Fatalf("a plain pane's progress bar gave it agent state %q, want none", got)
	}
	if got := agentStateOf(t, sess, agent); got != AgentStateNeedsInput {
		t.Fatalf("an attributed pane's warning = %q, want needs_input", got)
	}
	if got := sess.GetPTY(ptyIDOfWindow(t, sess, plain)).ProgressText(); got != "4;4;30" {
		t.Fatalf("the plain pane's progress text = %q, want 4;4;30", got)
	}
}

func quietTwoWindowSession(t *testing.T, d *Daemon, name string) (*Session, string, string) {
	t.Helper()
	sess, err := d.manager.CreateSession(name, &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	var ids [2]string
	for i := range ids {
		w, err := sess.AddDaemonWindowWith(NewWindowOptions{Command: []string{"cat"}, Focus: true}, nil)
		if err != nil {
			t.Fatalf("AddDaemonWindowWith: %v", err)
		}
		ids[i] = w.ID
	}
	return sess, ids[0], ids[1]
}

func hasItemFor(window string) func([]map[string]any) bool {
	return func(items []map[string]any) bool {
		for _, it := range items {
			if it["window"] == window {
				return true
			}
		}
		return false
	}
}

// TestPTYProgressParking checks the hand-off the VT callback uses: a parked state
// is returned once and collapses a burst to the newest value.
func TestPTYProgressParking(t *testing.T) {
	p := &PTY{}
	if _, ok := p.takeAgentProgress(); ok {
		t.Fatal("takeAgentProgress reported a state with none parked")
	}

	p.storeAgentProgress(vt.ProgressClear, 0)
	if state, ok := p.takeAgentProgress(); !ok || state != vt.ProgressClear {
		t.Fatalf("parked clear came back as (%d, %v), want (0, true)", state, ok)
	}
	if _, ok := p.takeAgentProgress(); ok {
		t.Fatal("a taken state was returned twice")
	}

	p.storeAgentProgress(vt.ProgressNormal, 40)
	p.storeAgentProgress(vt.ProgressError, 55)
	if state, ok := p.takeAgentProgress(); !ok || state != vt.ProgressError {
		t.Fatalf("a burst came back as (%d, %v), want the newest (error, true)", state, ok)
	}
}
