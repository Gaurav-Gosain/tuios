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
			answer := func() *ReadAgentPrompt { return d.promptAnswer(ag.sess, id, waitForAnswer).Prompt }
			final := func() bool {
				t.Helper()
				p := answer()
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

func TestReadWaitLosesTheIDWhileThePromptStaysQueued(t *testing.T) {
	d, _, work, c, other, worker := queueFixture(t)
	setAgentState(t, c, "work", worker, "working", "", "")
	target, ok := findWindowStatePtr(work.GetState(), worker)
	if !ok {
		t.Fatal("the worker is missing")
	}
	ticket, verr := d.queuePrompt(work, target, &queueEntry{text: "first", by: queueByShell, origin: queueOrigin{kind: queueByShell}})
	if verr != nil {
		t.Fatal(verr)
	}
	for range sentPromptsKept - 1 {
		d.notePrompt(work, other, "later")
	}
	if reply := d.promptAnswer(work, ticket.ID, waitForAnswer); reply.Prompt.Status != PromptAnswerQueued || reply.Prompt.Final {
		t.Fatalf("expected a pending prompt at the history limit, got %+v", reply.Prompt)
	}
	cs := &connState{viaLink: true, linkPeer: "home", done: make(chan struct{})}
	defer close(cs.done)
	type reply struct {
		result any
		err    *verbError
	}
	ended := make(chan reply, 1)
	go func() {
		result, err := d.readAnswer(cs, "", worker, ticket.ID, waitForAnswer, 10000, false)
		ended <- reply{result, err}
	}()
	eventually(t, "the read started", 2*time.Second, func() bool {
		d.ends.mu.Lock()
		defer d.ends.mu.Unlock()
		return len(d.ends.reads) > 0
	})
	d.notePrompt(work, other, "one more")
	select {
	case got := <-ended:
		if got.result != nil || got.err == nil || got.err.Code != ErrVerbInvalidParams {
			t.Fatalf("expected an unknown prompt ID, got %+v and %v", got.result, got.err)
		}
	case <-time.After(3 * time.Second * testDeadlineScale):
		t.Fatal("the read did not end after the prompt ID expired")
	}
	state, _ := d.queue.entryOf(worker, ticket.ID)
	if state != queueWaiting || !work.holdsWindowID(worker) {
		t.Fatal("the original prompt and the worker must both remain")
	}
}
