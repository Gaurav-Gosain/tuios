package session

import (
	"testing"
	"time"
)

// TestAWaitOutlivesAPromptThatWasJustAnswered: the state of the pane says that
// the agent asks until the agent reports again. After a key, the same prompt
// does not end a wait for the answer until the agent had its time to take it.
// Another prompt ends it at once.
func TestAWaitOutlivesAPromptThatWasJustAnswered(t *testing.T) {
	for _, mode := range []string{"stubborn", "two"} {
		t.Run(mode, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			ag := startBlockedAgent(t, d, sp, "settle", "claude-code", mode)
			id := d.notePrompt(ag.sess, ag.window, "count the files")
			final := func() bool {
				t.Helper()
				p := d.promptAnswer(ag.sess, id, waitForAnswer).Prompt
				if p.Status != PromptAnswerAsks {
					t.Fatalf("the prompt is %+v, want asks", p)
				}
				return p.Final
			}
			if !final() {
				t.Fatal("a prompt that nobody answered does not end the wait")
			}
			before, _ := d.lookAtPrompt(ag.sess, ag.window)
			result(t, callVerb(t, dialVerb(t, sp), "send-text", map[string]any{"session": "settle", "window": ag.window, "text": "1"}))
			eventually(t, "the agent read the key", 10*time.Second*testDeadlineScale, func() bool { return ag.received() == "1" })
			w, _ := d.windowOf(ag.window)
			pty := ag.sess.GetPTY(w.PTYID)
			if last := pty.answered.Load(); before.id == "" || last == nil || last.prompt != before.id {
				t.Fatalf("the answered prompt is %+v, want %q", last, before.id)
			}
			if mode == "two" {
				eventually(t, "the next prompt ends the wait", answerSettle/2, func() bool {
					p := d.promptAnswer(ag.sess, id, waitForAnswer).Prompt
					return p.Status == PromptAnswerAsks && p.Final
				})
				return
			}
			if final() {
				t.Error("the prompt that was just answered ends the wait")
			}
			pty.answered.Store(&typedAnswer{prompt: before.id, at: time.Now().Add(-answerSettle).UnixNano()})
			w.AgentStateAt = 0
			if d.answeredJustNow(ag.sess, w) || !final() {
				t.Error("a prompt that still stands after the key does not end the wait")
			}
		})
	}
}
