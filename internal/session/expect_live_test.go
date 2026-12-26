package session

import (
	"strings"
	"testing"
	"time"
)

func TestExpectReportedAgentInFront(t *testing.T) {
	for _, tc := range []struct{ program, harness string }{
		{"ssh", "claude-code"}, {"docker", "codex"}, {"mybot", "mybot"}, {"claude", "claude-code"},
	} {
		t.Run(tc.program, func(t *testing.T) {
			d, _, sess, c, _, b := queueFixture(t)
			agentInPane(t, d, sess, b, tc.program, "read -r reply\necho got-$reply\ncat\n")
			result(t, callP(c, t, "set-agent-state", map[string]any{"session": "work", "window": b, "state": "done", "harness": tc.harness}))
			for _, x := range []paneExpect{{Harness: tc.harness}, {AtRest: true}, {Harness: tc.harness, AtRest: true}} {
				if err := d.expectRefusal(sess, b, &x); err != nil {
					t.Errorf("check %+v refused %s: %v", x, tc.program, err)
				}
			}
			params := map[string]any{"session": "work", "window": b, "text": "reply-from-inbox\r", "expect": map[string]any{"harness": tc.harness, "at_rest": true}}
			result(t, callP(c, t, "send-text", params))
			eventually(t, "the reply reaches the pane", 3*time.Second, func() bool { return paneShows(t, d, sess, b, "got-reply-from-inbox") })
			putAgent(t, sess, b, tc.harness, "", AgentStateWorking)
			params["expect"] = map[string]any{"harness": tc.harness}
			params["text"] = "queued reply"
			result(t, callP(c, t, "queue-prompt", params))
		})
	}
}

func checkRestRefused(t *testing.T, d *Daemon, sess *Session, window string) {
	t.Helper()
	if err := d.expectRefusal(sess, window, &paneExpect{AtRest: true}); err == nil || err.Code != ErrVerbConditionFailed || err.Hint == nil || err.Hint.Param != "expect.at_rest" {
		t.Errorf("at_rest returned %v, want a foreground refusal", err)
	}
}

func TestExpectLiveHarness(t *testing.T) {
	d, _, sess, c, _, b := queueFixture(t)
	inFront(t, d, sess, b, "")
	putAgent(t, sess, b, "codex", "c1", AgentStateIdle)
	checkRestRefused(t, d, sess, b)
	for _, verb := range []string{"send-text", "queue-prompt"} {
		resp := callP(c, t, verb, map[string]any{"session": "work", "window": b, "text": "echo stale-record", "expect": map[string]any{"harness": "codex"}})
		refusedFor(t, resp, "expect.harness", verb)
	}
	if paneShows(t, d, sess, b, "stale-record") {
		t.Fatal("the shell received the message")
	}
	agentInPane(t, d, sess, b, "claude", "sleep 60\n")
	putAgent(t, sess, b, "codex", "c1", AgentStateIdle)
	checkRestRefused(t, d, sess, b)
	if d.expectRefusal(sess, b, &paneExpect{Harness: "codex"}) == nil {
		t.Fatal("another program was accepted")
	}
	putAgent(t, sess, b, "claude-code", "c1", AgentStateIdle)
	if verr := d.expectRefusal(sess, b, &paneExpect{Harness: "claude-code"}); verr != nil {
		t.Fatal(verr)
	}
}

func TestExpectMissingForeground(t *testing.T) {
	d, _, sess, _, _, b := queueFixture(t)
	target, _ := findWindowState(sess.GetState(), b)
	setPTY := func(id string) {
		t.Helper()
		if err := sess.mutateState(func(st *SessionState) error {
			i, err := findWindowStateIndex(st.Windows, b)
			if err == nil {
				st.Windows[i].PTYID = id
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	defer setPTY(target.PTYID)
	setPTY("missing")
	putAgent(t, sess, b, "codex", "c1", AgentStateIdle)
	checkRestRefused(t, d, sess, b)
	if d.expectRefusal(sess, b, &paneExpect{Harness: "codex"}) == nil {
		t.Error("the agent has no live program")
	}
	putAgent(t, sess, b, "", "", AgentStateNone)
	if d.expectRefusal(sess, b, &paneExpect{AtRest: true}) == nil {
		t.Error("a missing program is not evidence of a shell prompt")
	}
}

func TestExpectRestStates(t *testing.T) {
	d, _, sess, _, _, b := queueFixture(t)
	for state, word := range map[AgentState]string{
		AgentStateUnknown: "unknown", AgentStateErrored: "error", AgentStateLimitReached: "limit", AgentStateWorking: "work",
	} {
		putAgent(t, sess, b, "custom", "", state)
		if verr := d.expectRefusal(sess, b, &paneExpect{AtRest: true}); verr == nil || !strings.Contains(verr.Message, word) {
			t.Errorf("%s: got %v, want %q", state.Name(), verr, word)
		}
	}
}
