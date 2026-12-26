package session

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRetryKeepsTheFirstSubmission(t *testing.T) {
	t.Run("cancel", func(t *testing.T) { checkRetryStamp(t, false) })
	t.Run("read before retry", func(t *testing.T) { checkRetryStamp(t, true) })
	t.Run("late completion", checkLateCompletion)
}

func checkRetryStamp(t *testing.T, read bool) {
	t.Helper()
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.d.promptStallOverride = 400 * time.Millisecond
	id, e := queueRetryMail(t, p, "next")
	q := &p.d.queue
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
	if read {
		p.readNewest(t, id)
		eventually(t, "the retry ended", 2*time.Second, func() bool {
			q.mu.Lock()
			defer q.mu.Unlock()
			return e.state != queueDelivering
		})
		if _, err := p.pty.Write([]byte("!")); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the reader drained all input", time.Second, func() bool { return strings.HasSuffix(p.received(), "!") })
		if strings.Count(p.received(), "\r") != 1 {
			t.Fatalf("retried after a read: %q", p.received())
		}
		return
	}
	eventually(t, "the verified retry", 2*time.Second, func() bool {
		return strings.HasSuffix(p.received(), "\r\r")
	})
	if _, err := p.d.verbCancelQueued(&connState{}, mustJSON(map[string]any{"session": "proof", "id": e.id})); err == nil || err.Code != ErrVerbForbidden {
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

func queueRetryMail(t *testing.T, p *mailPane, text string) (uint64, *queueEntry) {
	t.Helper()
	p.d.SetMailWake(true)
	p.d.mailWake.mu.Lock()
	p.d.mailWake.grace = time.Hour
	p.d.mailWake.mu.Unlock()
	q := &p.d.queue
	q.mu.Lock()
	rest := q.rest
	q.rest = time.Hour
	q.mu.Unlock()
	m, _ := p.d.agents.send(p.sess.ID, AgentMessage{Kind: agentMsgDirect, From: p.lead, To: p.window, Text: text})
	p.d.noteMailSent(p.sess.ID, p.window, m.ID, queueOrigin{kind: queueByShell})
	p.fireWake(t)
	e := p.queuedWake(t)
	q.mu.Lock()
	recheck := e.recheck
	e.recheck = func() (string, func(), bool) {
		_, undo, ok := recheck()
		return text, undo, ok
	}
	q.rest = rest
	q.armLocked(p.d, p.window, q.panes[p.window], 0)
	q.mu.Unlock()
	return m.ID, e
}
