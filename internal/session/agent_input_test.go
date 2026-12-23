package session

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHookDoneWithoutVisibleBox(t *testing.T) {
	p := newSmallClaude(t, 7, smallClaudeTop)
	_, _, _ = p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateDone, Source: AgentSourceReport, Harness: "claude-code"})
	p.mail("ready")
	eventually(t, "delivery after Stop in a short pane", 5*time.Second, func() bool {
		return strings.Contains(p.received(), "│ ready") && strings.HasSuffix(p.received(), "\r")
	})
}

func TestHookSessionStartWithoutVisibleBox(t *testing.T) {
	p := newSmallClaude(t, 7, smallClaudeTop)
	if _, applied, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateIdle, Harness: "claude-code", SessionStart: true, SessionID: "new"}); err != nil || !applied {
		t.Fatalf("SessionStart: applied=%v, err=%v", applied, err)
	}
	if why, _ := p.d.agentInput(p.sess, p.window, inputAsk); why != "" {
		t.Fatalf("first ask held: %s", why)
	}
}

func TestAgentInputHoldsDraft(t *testing.T) {
	d, sp := startTestDaemon(t)
	s := makeSessionWithWindow(t, d, "draft")
	id := s.GetState().Windows[0].ID
	agentInPane(t, d, s, id, "claude", "stty raw -echo\nprintf '\\033[?2004h'\nsleep 60\n")
	pty := s.GetPTY(ptyIDOfWindow(t, s, id))
	_, _, _ = s.ApplyAgentReport(id, AgentReport{State: AgentStateDone, Source: AgentSourceReport, Harness: "claude-code"})
	box := proofBox + "\r\n❯ half a sentence\r\n" + proofBox
	paintPane(t, pty, box)
	local, link := dialVerb(t, sp), dialLink(t, sp)
	for _, tc := range []struct {
		c    *verbConn
		verb string
	}{
		{local, "ask-agent"},
		{link, "ask-agent"},
		{link, "send-text"},
	} {
		resp := callP(tc.c, t, tc.verb, map[string]any{"session": "draft", "window": id, "text": "question"})
		if errCode(t, resp) != ErrVerbAgentBlocked || !strings.Contains(jsonParams(resp), "draft") {
			t.Fatalf("%s: %v", tc.verb, resp)
		}
	}
	raw := jsonParams(map[string]any{"session": "draft", "window": id, "text": "question", "submit": true})
	if _, err := d.verbSendText(&connState{paneOnly: true}, []byte(raw)); err == nil || err.Code != ErrVerbAgentBlocked || !strings.Contains(err.Message, "draft") {
		t.Fatalf("send-text from another pane: %v", err)
	}
	if status, _, _, _ := d.typePromptWhile(s, id, []string{"queued"}, nil, inputQueued); status != PromptNotSent {
		t.Fatal("a queued prompt was typed over a draft")
	}
	if status, _, _ := d.typeFirstPrompt(s, id, "claude-code", "delegated"); status != PromptNotSent {
		t.Fatal("a first prompt was typed over a draft")
	}
	paintPane(t, pty, strings.Replace(box, " half a sentence", "", 1))
	pty.noteHumanKey([]byte("a"))
	resp := callP(link, t, "ask-agent", map[string]any{"session": "draft", "window": id, "text": "question", "force": true})
	if errCode(t, resp) != ErrVerbAgentBlocked || !strings.Contains(jsonParams(resp), "key") {
		t.Fatalf("recent key: %v", resp)
	}
}

func (d *Daemon) mailProof(sess *Session, window string) (string, mailProof) {
	return d.agentInput(sess, window, inputMail)
}

// TestMailAfterANumberedPrompt: the prompt that the hook reported is still above
// the box, and it starts with a number.
func TestMailAfterANumberedPrompt(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "printf '\\033[?2004h\\033[2J\\033[H❯ 1. Fix the login test\\r\\n  2. Update the docs\\r\\n⏺ Done.\\r\\n"+proofBox+"\\r\\n❯\\r\\n"+proofBox+"\\r\\n'\n"+proofReadLine)
	eventually(t, "the box is drawn", 5*time.Second, func() bool {
		return slices.Contains(p.pty.tailText(10), "⏺ Done.")
	})
	if why, _ := p.d.agentInput(p.sess, p.window, inputMail); why != mailHeldScreen {
		t.Fatalf("a choice that nobody sent: %q", why)
	}
	p.d.activity.add(p.sess.ID, p.sess.Name(), p.window, AgentActivityEntry{Kind: ActivityPrompt, Text: "1. Fix the login test"}, true)
	if why, _ := p.d.agentInput(p.sess, p.window, inputMail); why != "" {
		t.Fatalf("held because %q", why)
	}
}

func oldEnough(t *testing.T, p *mailPane) {
	t.Helper()
	target, _ := findWindowState(p.sess.GetState(), p.window)
	eventually(t, "the agent is older than the slack", 10*time.Second, func() bool {
		pid, front := p.d.agentInFront(p.sess, target)
		return front && !keyBeforeStart(time.Now().Add(-queueTypingQuiet).UnixNano(), pid)
	})
}

func (p *mailPane) typed(key string) {
	p.pty.noteHumanKeyAt([]byte(key), p.sess.paneAsks(p.window))
	for _, at := range []interface {
		Load() int64
		Store(int64)
	}{&p.pty.humanKeyAt, &p.pty.humanDraftAt} {
		if v := at.Load(); v > 0 {
			at.Store(v - int64(queueTypingQuiet))
		}
	}
}

// TestADraftOfTheTurnOutlivesItsEnd: the person writes a line while the agent
// works, and the turn ends. tuios cannot see the box, so the mail waits. A line
// that the person sent with Enter leaves an empty box.
func TestADraftOfTheTurnOutlivesItsEnd(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state AgentState
		keys  []string
		held  bool
	}{
		{"half a line", AgentStateWorking, []string{"delete the"}, true},
		{"a new line", AgentStateWorking, []string{"delete the", "\x1b\r"}, true},
		{"an answer after a draft", AgentStateNeedsInput, []string{"delete the", "\r"}, true},
		{"a sent line", AgentStateWorking, []string{"delete the", "\r"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newMailPane(t, "opencode", "opencode", "printf '\\033[?2004hAsk anything\\n'\n"+proofReadLine)
			oldEnough(t, p)
			report := func(state AgentState) {
				t.Helper()
				if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: state, Source: AgentSourceReport, Harness: "opencode"}); err != nil {
					t.Fatal(err)
				}
			}
			report(tc.state)
			for _, key := range tc.keys {
				p.typed(key)
				time.Sleep(time.Millisecond)
			}
			report(AgentStateDone)
			why, _ := p.d.agentInput(p.sess, p.window, inputMail)
			if want := map[bool]string{true: mailHeldKeys, false: ""}[tc.held]; why != want {
				t.Fatalf("held because %q, want %q", why, want)
			}
		})
	}
}

func TestAnUpgradeKeepsTheKeyOfThePerson(t *testing.T) {
	d, _ := startTestDaemon(t)
	s := makeSessionWithWindow(t, d, "upgrade")
	id := s.GetState().Windows[0].ID
	old := s.GetPTY(ptyIDOfWindow(t, s, id))
	old.noteHumanKey([]byte("delete the"))
	_, live := old.handoffCapture()
	next := &PTY{}
	next.restoreLive(live)
	if got := next.humanKeyAt.Load(); got == 0 || got != old.humanKeyAt.Load() || next.humanDraftAt.Load() != got {
		t.Fatalf("the new daemon has key %d and draft %d, want %d", got, next.humanDraftAt.Load(), old.humanKeyAt.Load())
	}
}

func TestPasteBufferHoldsDraft(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, _, b := twoWindowSession(t, d, "paste")
	agentInPane(t, d, s, b, "claude", "stty raw -echo\nprintf '\\033[?2004h'\nsleep 60\n")
	_, _, _ = s.ApplyAgentReport(b, AgentReport{State: AgentStateDone, Source: AgentSourceReport, Harness: "claude-code"})
	pty := s.GetPTY(ptyIDOfWindow(t, s, b))
	box := proofBox + "\r\n❯ half a sentence\r\n" + proofBox
	paintPane(t, pty, box)
	result(t, callP(dialVerb(t, sp), t, "set-buffer", map[string]any{"name": "note", "data": "more"}))
	params := []byte(jsonParams(map[string]any{"session": "paste", "window": b, "name": "note"}))
	if _, err := d.verbPasteBuffer(&connState{paneOnly: true}, params); err == nil || err.Code != ErrVerbAgentBlocked || !strings.Contains(err.Message, "draft") {
		t.Fatalf("paste-buffer over a draft: %v", err)
	}
	paintPane(t, pty, strings.Replace(box, " half a sentence", "", 1))
	if _, err := d.verbPasteBuffer(&connState{paneOnly: true}, params); err != nil {
		t.Fatalf("paste-buffer into an empty box: %v", err)
	}
}

// TestAllowBlockedStillAnswers: an agent that read the prompt and may answer it
// passes allow_blocked. A key that the person just pressed still holds the text.
func TestAllowBlockedStillAnswers(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, _, b := twoWindowSession(t, d, "answer")
	agentInPane(t, d, s, b, "claude", "stty raw -echo\nprintf '\\033[?2004h'\nsleep 60\n")
	_, _, _ = s.ApplyAgentReport(b, AgentReport{State: AgentStateNeedsInput, Kind: "question", Source: AgentSourceReport, Harness: "claude-code"})
	pty := s.GetPTY(ptyIDOfWindow(t, s, b))
	result(t, callP(dialVerb(t, sp), t, "set-buffer", map[string]any{"name": "note", "data": "1"}))
	pane := &connState{paneOnly: true}
	type call struct {
		name string
		run  func(params []byte) (any, *verbError)
	}
	for _, c := range []call{
		{"send-text", func(p []byte) (any, *verbError) { return d.verbSendText(pane, p) }},
		{"send-keys", func(p []byte) (any, *verbError) { return d.verbSendKeys(pane, p) }},
		{"paste-buffer", func(p []byte) (any, *verbError) { return d.verbPasteBuffer(pane, p) }},
	} {
		params := map[string]any{"session": "answer", "window": b, "text": "1", "keys": "1", "name": "note"}
		if _, err := c.run([]byte(jsonParams(params))); err == nil || err.Code != ErrVerbAgentBlocked {
			t.Errorf("%s into a prompt: %v", c.name, err)
		}
		params["allow_blocked"] = true
		pty.humanKeyAt.Store(0)
		if _, err := c.run([]byte(jsonParams(params))); err != nil {
			t.Errorf("%s with allow_blocked: %v", c.name, err)
		}
		pty.noteHumanKey([]byte("a"))
		if _, err := c.run([]byte(jsonParams(params))); err == nil {
			t.Errorf("%s with allow_blocked typed while the person types", c.name)
		}
	}
}
