package session

import (
	"strings"
	"testing"
	"time"
)

func putAgent(t *testing.T, sess *Session, window, harness, conversation string, state AgentState) {
	t.Helper()
	err := sess.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, window)
		if err != nil {
			return err
		}
		w := &st.Windows[i]
		w.AgentHarness, w.AgentSessionID, w.AgentState = harness, conversation, state
		w.AgentStateAt = time.Now().UnixNano()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func refusedFor(t *testing.T, resp map[string]any, param, why string) {
	t.Helper()
	mustRefuse(t, resp, ErrVerbConditionFailed, why)
	hint, _ := resp["error"].(map[string]any)["hint"].(map[string]any)
	if hint["param"] != param {
		t.Fatalf("%s: the hint names %v, want %s", why, hint["param"], param)
	}
}

// TestExpectHoldsEachVerbThatActsOnAPane: a verb that acts on a pane does
// nothing when the pane is not as the caller saw it, and the hint says what
// differs. An agent_session_id that one side does not know is no difference.
func TestExpectHoldsEachVerbThatActsOnAPane(t *testing.T) {
	d, sp, sess, c, _, b := queueFixture(t)
	result(t, callP(c, t, "set-buffer", map[string]any{"name": "one", "data": "typed-by-buffer"}))
	verbs := map[string]map[string]any{
		"send-keys":     {"keys": "typed-by-keys", "literal": true},
		"send-text":     {"text": "typed-by-text"},
		"paste-buffer":  {"name": "one"},
		"queue-prompt":  {"text": "typed-by-queue"},
		"cancel-queued": {"all": true},
		"close-window":  {},
	}
	call := func(verb string, expect map[string]any) map[string]any {
		params := map[string]any{"session": "work", "window": b, "expect": expect}
		for k, v := range verbs[verb] {
			params[k] = v
		}
		return callP(c, t, verb, params)
	}
	for _, pane := range []struct {
		harness, conversation string
		state                 AgentState
		expect                map[string]any
		param                 string
	}{
		{"codex", "c1", AgentStateIdle, map[string]any{"harness": "claude-code"}, "expect.harness"},
		{"", "", AgentStateNone, map[string]any{"harness": "claude-code"}, "expect.harness"},
		{"codex", "c2", AgentStateIdle, map[string]any{"harness": "codex", "agent_session_id": "c1"}, "expect.agent_session_id"},
		{"codex", "c1", AgentStateNeedsInput, map[string]any{"no_question": true}, "expect.no_question"},
		{"codex", "c1", AgentStateNeedsInput, map[string]any{"at_rest": true}, "expect.at_rest"},
		{"codex", "c1", AgentStateWorking, map[string]any{"at_rest": true}, "expect.at_rest"},
	} {
		putAgent(t, sess, b, pane.harness, pane.conversation, pane.state)
		for verb := range verbs {
			refusedFor(t, call(verb, pane.expect), pane.param, verb)
		}
	}
	err := sess.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, b)
		if err == nil {
			st.Windows[i].AgentHarness, st.Windows[i].AgentState = "", AgentStateIdle
			sess.agentClaims[b] = agentClaim{harness: "codex"}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	agentInPane(t, d, sess, b, "codex", "cat\n")
	result(t, call("cancel-queued", map[string]any{"harness": "codex"}))
	refusedFor(t, callP(c, t, "respond", map[string]any{"session": "work", "window": b, "action": "approve", "human_nonce": attachTUI(t, sp, "work").HumanNonce(), "expect": map[string]any{"harness": "claude-code"}}), "expect.harness", "respond")
	for verb := range verbs {
		mustRefuse(t, call(verb, map[string]any{"at_lunch": true}), ErrVerbInvalidParams, verb+" with a condition that tuios does not know")
		mustRefuse(t, callP(c, t, verb, map[string]any{"session": "work", "keys": "a", "text": "a", "id": "q1", "expect": map[string]any{"at_rest": true}}), ErrVerbInvalidParams, verb+" with expect and no window")
	}
	if _, ok := findWindowState(sess.GetState(), b); !ok || paneShows(t, d, sess, b, "typed-by") {
		t.Fatal("a refused verb changed the pane")
	}
	putAgent(t, sess, b, "", "", AgentStateNone)
	result(t, call("send-text", map[string]any{"no_question": true, "agent_session_id": "c1"}))
	eventually(t, "the text", 5*time.Second, func() bool { return paneShows(t, d, sess, b, "typed-by-text") })
}

// TestExpectLooksAsItTypes: a question that opens after the call came in and
// before the key is typed holds the key.
func TestExpectLooksAsItTypes(t *testing.T) {
	d, sp, sess, _, _, b := queueFixture(t)
	putAgent(t, sess, b, "", "", AgentStateIdle)
	pty, err := d.resolvePTYForTarget(sess, b)
	if err != nil {
		t.Fatal(err)
	}
	for verb, params := range map[string]map[string]any{
		"send-keys": {"keys": "late-key", "literal": true},
		"send-text": {"text": "late-key"},
	} {
		putAgent(t, sess, b, "", "", AgentStateIdle)
		release := pty.deliveryHold.take()
		got := make(chan map[string]any, 1)
		c := dialVerb(t, sp)
		params["session"], params["window"], params["expect"] = "work", b, map[string]any{"no_question": true}
		go func() { got <- callP(c, t, verb, params) }()
		select {
		case resp := <-got:
			t.Fatalf("%s did not wait for the pane: %v", verb, resp)
		case <-time.After(200 * time.Millisecond):
		}
		putAgent(t, sess, b, "", "", AgentStateNeedsInput)
		release()
		refusedFor(t, <-got, "expect.no_question", verb)
	}
	if paneShows(t, d, sess, b, "late-key") {
		t.Fatal("the key went to the question")
	}
}

// TestExpectOfAQueuedMessage: a message for one agent is not typed to the agent
// that took its place. It waits for the person, who can let it go in. When the
// agent leaves the pane, the Inbox says that the message was not typed.
func TestExpectOfAQueuedMessage(t *testing.T) {
	d, _, sess, c, _, b := queueFixture(t)
	agentInPane(t, d, sess, b, "codex", "sleep 60\n")
	putAgent(t, sess, b, "codex", "c1", AgentStateWorking)
	queue := func() {
		t.Helper()
		result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "for-the-first", "expect": map[string]any{"harness": "codex", "agent_session_id": "c1"}}))
	}
	queue()
	putAgent(t, sess, b, "codex", "c2", AgentStateIdle)
	d.deliverQueued(b)
	eventually(t, "the message asks", 5*time.Second, func() bool {
		d.deliverQueued(b)
		got := queuedEntries(t, c, b)
		return len(got) == 1 && got[0]["state"] == queueAsks
	})
	if paneShows(t, d, sess, b, "for-the-first") {
		t.Fatal("the message went to another conversation")
	}
	var saved handoffQueue
	roundTripJSON(t, d.queue.handoffState(), &saved)
	var restored agentQueues
	restored.restore(saved)
	if restored.count(b) != 1 {
		t.Fatal("the queue lost its entry during handoff")
	}
	e := restored.panes[b].entries[0]
	if e.state != queueAsks || e.expect == nil || e.expect.Harness != "codex" || e.expect.AgentSessionID != "c1" {
		t.Fatalf("handoff changed the question or its target: %s, %+v", e.state, e.expect)
	}
	result(t, callP(c, t, "cancel-queued", map[string]any{"session": "work", "window": b, "all": true}))

	putAgent(t, sess, b, "codex", "c1", AgentStateWorking)
	queue()
	setAgentState(t, c, "work", b, "none", "", "")
	eventually(t, "the notice", 5*time.Second, func() bool {
		items, _ := listAttention(t, c, "")
		for _, it := range items {
			if s, _ := it["summary"].(string); it["window"] == b && strings.HasPrefix(s, "The message from a shell") {
				return true
			}
		}
		return false
	})
}

// TestExpectRestOfAPaneWithoutAnAgent: close-window with at_rest keeps a pane
// with no agent that runs a program, and closes it at the shell prompt.
func TestExpectRestOfAPaneWithoutAnAgent(t *testing.T) {
	d, _, sess, c, _, b := queueFixture(t)
	target, _ := findWindowState(sess.GetState(), b)
	runs := func() bool {
		info, running := d.foregroundResolver(sess)(target.PTYID)
		return running && !(info.atShell() && plainShell(info))
	}
	atRest := map[string]any{"session": "work", "window": b, "expect": map[string]any{"at_rest": true}}
	inFront(t, d, sess, b, "")
	result(t, callP(c, t, "send-text", map[string]any{"session": "work", "window": b, "text": "sleep 600\r"}))
	eventually(t, "the program", 10*time.Second, runs)
	refusedFor(t, callP(c, t, "close-window", atRest), "expect.at_rest", "close-window")
	result(t, callP(c, t, "send-keys", map[string]any{"session": "work", "window": b, "keys": "ctrl+c"}))
	inFront(t, d, sess, b, "")
	result(t, callP(c, t, "close-window", atRest))
	if _, still := findWindowState(sess.GetState(), b); still {
		t.Fatal("the pane is still there")
	}
}
