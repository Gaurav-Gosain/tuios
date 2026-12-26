package session

import (
	"strings"
	"testing"
)

func TestExpectLiveHarness(t *testing.T) {
	d, _, sess, c, _, b := queueFixture(t)
	inFront(t, d, sess, b, "")
	putAgent(t, sess, b, "codex", "c1", AgentStateIdle)
	for _, verb := range []string{"send-text", "queue-prompt"} {
		resp := callP(c, t, verb, map[string]any{"session": "work", "window": b, "text": "echo stale-record", "expect": map[string]any{"harness": "codex"}})
		refusedFor(t, resp, "expect.harness", verb)
	}
	if paneShows(t, d, sess, b, "stale-record") {
		t.Fatal("the shell received the message")
	}
	agentInPane(t, d, sess, b, "claude", "sleep 60\n")
	putAgent(t, sess, b, "codex", "c1", AgentStateIdle)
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
