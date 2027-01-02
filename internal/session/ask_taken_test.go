package session

import (
	"strings"
	"testing"
	"time"
)

const openCodeEmptyBox = "  a tip\r\n\r\n ┃\r\n ┃  Ask anything… \"Fix a TODO in the codebase\"\r\n ┃\r\n ┃  Build · Muse Spark 1.3 Free OpenCode Zen\r\n ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀\r\n        tab agents  ctrl+p commands"

// TestAskUntilTaken: an ask that ends when the agent took the text, for an
// agent whose conversation tuios cannot read. The state of the agent is the
// proof. It types nothing at a question, over a draft, or into the shell that
// the agent left.
func TestAskUntilTaken(t *testing.T) {
	d, sp := startTestDaemon(t)
	s := makeSessionWithWindow(t, d, "taken")
	id := s.GetState().Windows[0].ID
	pty := s.GetPTY(ptyIDOfWindow(t, s, id))
	report := func(state AgentState) {
		t.Helper()
		if _, applied, err := s.ApplyAgentReport(id, AgentReport{State: state, Source: AgentSourceReport, Harness: "opencode"}); err != nil || !applied {
			t.Fatalf("report %s: applied=%v, err=%v", state.Name(), applied, err)
		}
	}
	c := dialVerb(t, sp)
	ask := func(stall int) map[string]any {
		return callP(c, t, "ask-agent", map[string]any{"session": "taken", "window": id, "text": "count the files", "until": "taken", "ready_timeout": 2000, "stall_timeout": stall})
	}
	refused := func(why string) {
		t.Helper()
		before := pty.typedSeq.Load()
		if resp := ask(300); errCode(t, resp) != ErrVerbAgentBlocked {
			t.Errorf("%s: %v", why, resp)
		}
		if pty.typedSeq.Load() != before {
			t.Errorf("%s: the text was typed", why)
		}
	}

	report(AgentStateIdle)
	refused("a shell that the agent left")

	agentInPane(t, d, s, id, "opencode", "stty raw -echo\nprintf '\\033[?2004h'\nsleep 60\n")
	report(AgentStateNeedsInput)
	refused("a question")
	report(AgentStateIdle)
	paintPane(t, pty, strings.Replace(openCodeEmptyBox, "Ask anything… \"Fix a TODO in the codebase\"", "half a thought", 1))
	refused("a draft")

	paintPane(t, pty, openCodeEmptyBox)
	prompt, _ := result(t, ask(300))["prompt"].(map[string]any)
	if prompt["taken"] != false || prompt["proof"] != nil {
		t.Errorf("no sign from the agent: %v", prompt)
	}

	paintPane(t, pty, openCodeEmptyBox)
	typed := pty.typedSeq.Load()
	go func() {
		for pty.typedSeq.Load() < typed+2 && d.ctx.Err() == nil {
			<-time.After(5 * time.Millisecond)
		}
		<-time.After(100 * time.Millisecond)
		_, _, _ = s.ApplyAgentReport(id, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "opencode"})
	}()
	start := time.Now()
	res := result(t, ask(5000))
	prompt, _ = res["prompt"].(map[string]any)
	if prompt["taken"] != true || prompt["proof"] != PromptProofState || prompt["id"] != res["id"] || res["state"] != "working" {
		t.Errorf("the agent took the text: %v", res)
	}
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("the ask came back after %v and waited for more than the taking", took)
	}
	if read := result(t, callP(c, t, "read-agent-messages", map[string]any{"session": "taken"})); len(read["messages"].([]any)) != 0 {
		t.Errorf("a text left mail for an answer that nobody waits for: %v", read["messages"])
	}
}

// TestOutputIsNoProofOfTaking: tuios has no rule that shows aider at work, so
// only its output follows the text. An echo prints too, so that proves nothing.
func TestOutputIsNoProofOfTaking(t *testing.T) {
	d, sp := startTestDaemon(t)
	s := makeSessionWithWindow(t, d, "prints")
	id := s.GetState().Windows[0].ID
	agentInPane(t, d, s, id, "aider", "stty raw -echo\ncat\n")
	if _, applied, err := s.ApplyAgentReport(id, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: "aider"}); err != nil || !applied {
		t.Fatalf("idle report: applied=%v, err=%v", applied, err)
	}
	c := dialVerb(t, sp)
	res := result(t, callP(c, t, "ask-agent", map[string]any{"session": "prints", "window": id, "text": "count the files", "until": "taken", "stall_timeout": 700}))
	prompt, _ := res["prompt"].(map[string]any)
	if prompt["taken"] != false || prompt["status"] != PromptAnswerUnclear {
		t.Errorf("an echo counts as proof: %v", res)
	}
}
