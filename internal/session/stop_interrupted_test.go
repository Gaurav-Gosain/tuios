package session

import (
	"testing"
	"time"
)

func TestStopClaudeWithoutHook(t *testing.T) {
	p := recordedAgent(t, "claude")
	reportAs(t, p.sess, p.window, AgentStateWorking, "claude-code")
	const box = "\r\n" + proofBox + "\r\n❯ \r\n" + proofBox + "\r\n"
	const interrupted = "∷ Interrupted · What should Claude do instead?"
	paintPane(t, p.pty, interrupted+"\r\n✻ Thinking… (3s · ↓ 23 tokens)"+box+"  ⏵⏵ auto mode on · esc to interrupt")
	target, _ := findWindowStatePtr(p.sess.GetState(), p.window)
	if _, err := p.d.queuePrompt(p.sess, target, &queueEntry{origin: queueOrigin{kind: queueByShell}, text: "continue"}); err != nil {
		t.Fatal(err)
	}
	args := mustJSON(map[string]any{"session": "proof", "window": p.window})
	done := make(chan *verbError, 1)
	go func() { _, err := p.d.verbStopTurn(&connState{}, args); done <- err }()
	eventually(t, "Escape", time.Second, func() bool { return p.received() == "\x1b" })
	paintPane(t, p.pty, interrupted+box+"  ? for shortcuts")
	select {
	case err := <-done:
		t.Fatalf("accepted an old interruption: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	paintPane(t, p.pty, interrupted+"\r\n"+interrupted+"\r\n"+proofBox+"\r\n❯ my draft\r\n"+proofBox+"\r\n  ? for shortcuts")
	select {
	case err := <-done:
		t.Fatalf("accepted draft: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	paintPane(t, p.pty, interrupted+"\r\n"+interrupted+box+"  ? for shortcuts")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stop still waits for the hook")
	}
	eventually(t, "queued prompt after interruption", 2*time.Second, func() bool { return p.received() == "\x1b"+bracketedPasteStart+"continue"+bracketedPasteEnd+"\r" })
	reportAs(t, p.sess, p.window, AgentStateWorking, "claude-code")
}
