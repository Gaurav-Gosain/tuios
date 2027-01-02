package session

import (
	"testing"
	"time"
)

func TestChildWakeKeepsItsDeadlineDuringScreenScan(t *testing.T) {
	p := recordedAgent(t, "codex")
	d, s, window := p.d, p.sess, p.window
	for _, state := range []AgentState{AgentStateIdle, AgentStateUnknown} {
		if _, ok, err := s.ApplyAgentReport(window, AgentReport{State: state, Source: AgentSourceStall, Harness: "codex"}); err != nil || !ok {
			t.Fatalf("report %s: %v %v", state, ok, err)
		}
	}
	paintPane(t, p.pty, recordedPane(t, "codex-0.179.0", 1))
	s.idle.noteHarnessSeen(window, "codex", 0, time.Now().Add(-time.Minute))
	d.queue.mu.Lock()
	d.queue.rest = time.Hour
	d.queue.mu.Unlock()
	w := &d.mailWake
	w.mu.Lock()
	w.gap = 30 * time.Second
	w.recent = map[string]time.Time{window: time.Now()}
	w.mu.Unlock()
	id := p.mail("child question")
	d.hurryMailWake(window, id)
	w.mu.Lock()
	timer := w.panes[window].timer
	stopped := timer != nil && timer.Stop()
	w.recent[window] = time.Now().Add(-childWaitGap)
	w.mu.Unlock()
	if !stopped {
		t.Fatal("the child wake has no pending timer")
	}
	d.mailWakeLook(window, timer)
	target, _ := findWindowState(s.GetState(), window)
	if !d.agentReady(&target, fanReadyStates) {
		t.Fatalf("the scan left the agent in %s", target.AgentState.Name())
	}
	p.queuedWake(t)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.panes[window].timer != nil {
		t.Fatal("the scan armed another timer")
	}
}
