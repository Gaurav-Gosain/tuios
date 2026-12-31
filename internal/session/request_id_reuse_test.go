package session

import (
	"testing"
	"time"
)

func TestRequestIDWithAnotherMessageIsRefused(t *testing.T) {
	dir := t.TempDir()
	d, sp := startTestDaemonInDir(t, dir)
	sess, other, pane := twoWindowSession(t, d, "work")
	d.queue.rest = time.Hour
	setAgentState(t, dialVerb(t, sp), "work", pane, "working", "", "")
	sess.persistNow()
	prompt := func(text string) map[string]any {
		return map[string]any{"session": "work", "window": pane, "text": text, "client_id": "retry-1"}
	}
	mail := func(to, text string) map[string]any {
		return map[string]any{"session": "work", "to": to, "from": "planner", "text": text, "delivery_id": "retry-1"}
	}
	check := func(d *Daemon, sp string) {
		t.Helper()
		link := func() *verbConn { return dialLink(t, sp) }
		first := result(t, callP(link(), t, "queue-prompt", prompt("build")))
		if again := result(t, callP(link(), t, "queue-prompt", prompt("build"))); again["id"] != first["id"] {
			t.Errorf("the retry got another prompt: %v, %v", first, again)
		}
		if code := errCode(t, callP(link(), t, "queue-prompt", prompt("deploy"))); code != ErrVerbInvalidParams {
			t.Errorf("another prompt with the same ID: %s", code)
		}
		sent := result(t, callP(link(), t, "send-agent-message", mail(pane, "ready")))
		if again := result(t, callP(link(), t, "send-agent-message", mail(pane, "ready"))); again["message_id"] != sent["message_id"] {
			t.Errorf("the retry got another message: %v, %v", sent, again)
		}
		for _, p := range []map[string]any{mail(pane, "failed"), mail(other, "ready")} {
			if code := errCode(t, callP(link(), t, "send-agent-message", p)); code != ErrVerbInvalidParams {
				t.Errorf("message %v with the same ID: %s", p, code)
			}
		}
		if n := d.queue.total.Load(); n != 1 {
			t.Errorf("%d prompts wait, want 1", n)
		}
	}
	check(d, sp)
	d.Stop()
	next, path := startTestDaemonInDir(t, dir)
	setAgentState(t, dialVerb(t, path), "work", pane, "working", "", "")
	check(next, path)
}
