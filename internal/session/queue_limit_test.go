package session

import (
	"testing"
	"time"
)

func TestQueueResumesAfterUsageLimit(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	paintPane(t, p.pty, "■ You’ve hit your usage limit.\r\n› Ask Codex to do anything\r\n  ? for shortcuts")
	if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateErrored, Harness: "codex", Message: "Usage limit reached"}); err != nil || !ok {
		t.Fatalf("report: %v %v", ok, err)
	}
	target, _ := findWindowStatePtr(p.sess.GetState(), p.window)
	if p.d.readPaneRest(p.sess, target).ready {
		t.Fatal("the usage limit still shows")
	}
	if _, err := p.d.queuePrompt(p.sess, target, &queueEntry{origin: queueOrigin{kind: queueByShell}, text: "continue"}); err != nil {
		t.Fatal(err)
	}
	paintPane(t, p.pty, "› my draft\r\n  ? for shortcuts")
	if p.d.readPaneRest(p.sess, target).ready {
		t.Fatal("a person has a draft")
	}
	paintPane(t, p.pty, "› Ask Codex to do anything\r\n  ? for shortcuts")
	want := bracketedPasteStart + "continue" + bracketedPasteEnd + "\r"
	eventually(t, "the queue resumes at the empty prompt", 3*time.Second, func() bool { return p.received() == want })
	reportAs(t, p.sess, p.window, AgentStateWorking, "codex")
	eventually(t, "the queue drains", time.Second, func() bool { return p.d.queue.count(p.window) == 0 })
}

func TestQueueUsesTheReportedReset(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	w, _ := findWindowStatePtr(p.sess.GetState(), p.window)
	w.AgentState = AgentStateErrored
	w.AgentStateAt = time.Now().Add(-time.Hour).UnixNano()
	for _, tc := range []struct {
		message string
		ready   bool
	}{
		{"Usage limit reached. Try again at 2099-01-02T03:04:05Z.", false},
		{"Usage limit reached. Try again at 2025-01-02T03:04:05Z.", true},
		{"Usage limit reached. Try again " + time.Now().Add(-30*time.Minute).Format("Jan 2 at 3:04 PM") + ".", true},
		{"Usage limit reached. Try again " + time.Now().Add(30*time.Minute).Format("Jan 2 at 3:04 PM") + ".", false},
		{"Build failed", false},
	} {
		w.AgentMessage = tc.message
		paintPane(t, p.pty, "■ You’ve hit your usage limit. "+tc.message+"\r\n› Ask Codex to do anything\r\n  ? for shortcuts")
		if got := p.d.readPaneRest(p.sess, w).ready; got != tc.ready {
			t.Errorf("%s: ready %v", tc.message, got)
		}
	}
}

// TestQueueWaitsForTheLaterReset has an old report whose reset has passed and a
// screen that shows a new limit, and the other way round.
func TestQueueWaitsForTheLaterReset(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	w, _ := findWindowStatePtr(p.sess.GetState(), p.window)
	w.AgentState = AgentStateErrored
	w.AgentStateAt = time.Now().Add(-time.Hour).UnixNano()
	const past, future = "2025-01-02T03:04:05Z", "2099-01-02T03:04:05Z"
	for _, tc := range []struct {
		report, screen string
		ready          bool
	}{
		{past, future, false},
		{future, past, false},
		{past, past, true},
	} {
		w.AgentMessage = "Usage limit reached. Try again at " + tc.report + "."
		paintPane(t, p.pty, "■ You’ve hit your usage limit. Try again at "+tc.screen+".\r\n› Ask Codex to do anything\r\n  ? for shortcuts")
		if got := p.d.readPaneRest(p.sess, w).ready; got != tc.ready {
			t.Errorf("report %s, screen %s: ready %v", tc.report, tc.screen, got)
		}
	}
}

func TestSteerAfterUsageLimit(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	c := dialVerb(t, p.d.manager.SocketPath())
	steer := func() map[string]any {
		return callP(c, t, "steer-agent", map[string]any{"session": "proof", "window": p.window, "text": "continue"})
	}
	if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateErrored, Harness: "codex", Message: "Usage limit reached"}); err != nil || !ok {
		t.Fatalf("report: %v %v", ok, err)
	}
	for _, screen := range []string{"■ You’ve hit your usage limit.\r\n› Ask Codex to do anything", "› my draft"} {
		paintPane(t, p.pty, screen+"\r\n  ? for shortcuts")
		if code := errCode(t, steer()); code != ErrVerbNotReady {
			t.Fatalf("unsafe prompt: %s", code)
		}
	}
	paintPane(t, p.pty, "› Ask Codex to do anything\r\n  ? for shortcuts")
	result(t, steer())
	want := bracketedPasteStart + "continue" + bracketedPasteEnd + "\r"
	eventually(t, "only the empty prompt receives the correction", time.Second, func() bool { return p.received() == want })
}
