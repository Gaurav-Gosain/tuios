package session

import (
	"testing"
	"time"
)

func TestConfirmedPromptUpdatesScreenState(t *testing.T) {
	p := recordedAgent(t, "agy")
	paintPane(t, p.pty, recordedPane(t, "antigravity-1.6.2", 3))
	if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateIdle, Source: AgentSourceScreen, Harness: "antigravity"}); err != nil || !ok {
		t.Fatalf("idle report: %v %v", ok, err)
	}
	gate := p.d.newPromptGate(p.sess, p.window)
	id := p.d.notePrompt(p.sess, p.window, "test")
	gate.markSubmitted(time.Now())
	paintPane(t, p.pty, recordedPane(t, "antigravity-1.6.2", 2))
	if err := p.d.confirmPrompt(p.sess, mailProof{pty: p.pty}, gate, id); err != nil {
		t.Fatal(err)
	}
	if state, _ := p.sess.windowAgentState(p.window); state != AgentStateWorking {
		t.Fatalf("the screen confirmed the prompt, got state %s", state.Name())
	}
}
