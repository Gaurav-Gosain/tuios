package session

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRetryKeepsTheFirstSubmission(t *testing.T) {
	t.Run("cancel", checkRetryStamp)
	t.Run("late completion", checkLateCompletion)
}

func checkRetryStamp(t *testing.T) {
	t.Helper()
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.d.promptStallOverride = 400 * time.Millisecond
	target, _ := findWindowState(p.sess.GetState(), p.window)
	e := &queueEntry{mailWake: true, origin: queueOrigin{kind: queueByShell}, text: "next"}
	e.recheck = func() (string, func(), bool) { return "next", func() {}, true }
	res, err := p.d.queuePrompt(p.sess, target, e)
	if err != nil {
		t.Fatal(err)
	}
	stamp := func() int64 {
		p.d.queue.mu.Lock()
		defer p.d.queue.mu.Unlock()
		return e.submitted
	}
	eventually(t, "the first Enter was recorded", 2*time.Second, func() bool {
		return stamp() != 0 && strings.HasSuffix(p.received(), "\r")
	})
	first := stamp()
	paintPane(t, p.pty, "› next\r\n  ? for shortcuts")
	eventually(t, "the verified retry", 2*time.Second, func() bool {
		return strings.HasSuffix(p.received(), "\r\r")
	})
	if _, err := p.d.verbCancelQueued(&connState{}, mustJSON(map[string]any{"session": "proof", "id": res.ID})); err == nil || err.Code != ErrVerbForbidden {
		t.Fatalf("cancel during delivery: %v", err)
	}
	if got := stamp(); got != first {
		t.Fatalf("the retry changed the submission time from %d to %d", first, got)
	}
}

func checkLateCompletion(t *testing.T) {
	t.Helper()
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.d.promptStallOverride = 200 * time.Millisecond
	finished := make(chan string, 1)
	go func() {
		status, _, _, _ := p.d.typePromptWhile(p.sess, p.window, []string{"next"}, nil, inputMail)
		finished <- status
	}()
	eventually(t, "the first Enter", 2*time.Second, func() bool { return strings.HasSuffix(p.received(), "\r") })
	release := sync.OnceFunc(p.pty.deliveryHold.take())
	defer release()
	paintPane(t, p.pty, "› next\r\n  ? for shortcuts")
	select {
	case result := <-finished:
		t.Fatalf("the sender returned %s before the retry", result)
	case <-time.After(2 * p.d.promptStall()):
	}
	for _, state := range []AgentState{AgentStateWorking, AgentStateDone} {
		if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: state, Source: AgentSourceReport, Harness: "codex"}); err != nil || !ok {
			t.Fatalf("%s: %v %v", state.Name(), ok, err)
		}
	}
	release()
	status := <-finished
	if _, err := p.pty.Write([]byte("!")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the reader drained all input", time.Second, func() bool { return strings.HasSuffix(p.received(), "!") })
	if status != PromptSent || strings.Count(p.received(), "\r") != 1 {
		t.Fatalf("late completion: %s, input %q", status, p.received())
	}
}
