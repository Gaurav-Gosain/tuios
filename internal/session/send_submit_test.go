package session

import (
	"strings"
	"testing"
	"time"
)

const submitCodexBox = "printf '\\033[?2004h\\033[2J\\033[H› Ask Codex to do anything\\r\\n  ? for shortcuts'\n"

func TestSendTextWaitsForAcceptance(t *testing.T) {
	for _, tc := range []struct {
		name, screen, want string
	}{
		{"lost enter", "› [Pasted Content 2400 chars]\\r\\n  ? for shortcuts", "contains text"},
		{"no proof", "›\\r\\n  ? for shortcuts", "is empty"},
		{"accepted", "• Working (2s • esc to interrupt)\\r\\n›\\r\\n  ? for shortcuts", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newMailPane(t, "codex", "codex", "stty raw -echo\n"+submitCodexBox+
				"IFS= read -r -d '~' start; IFS= read -r -d '~' line\nprintf '%s~%s~' \"$start\" \"$line\" > \"$out\"\ndd bs=1 count=1 >> \"$out\" 2>/dev/null\nprintf '\\033[2J\\033[H"+tc.screen+"'\nread -r more\n")
			p.d.promptStallOverride = 500 * time.Millisecond
			text := strings.Repeat("abcdef", 400)
			got, err := p.d.verbSendText(&connState{}, mustJSON(map[string]any{
				"session": "proof", "window": p.window, "text": text, "submit": true, "wait": true,
			}))
			if tc.want != "" {
				if err == nil || err.Code != ErrVerbPromptStalled || !strings.Contains(err.Message, tc.want) {
					t.Errorf("want a stall that says the box %s, got %v, %v", tc.want, got, err)
				}
			} else if err != nil || got.(map[string]any)["taken"] != true {
				t.Errorf("want proof of acceptance, got %v, %v", got, err)
			}
			if p.received() != bracketedPasteStart+text+bracketedPasteEnd+"\r" {
				t.Errorf("the agent received %d bytes", len(p.received()))
			}
			if prompts := p.d.queue.sent.typedInto(p.window); len(prompts) != 1 || prompts[0].Took != (tc.want == "") || prompts[0].Stalled != (tc.want != "") {
				t.Errorf("wrong delivery record for %s", tc.name)
			}
		})
	}
}

func TestSendTextWaitRefusesOccupiedBox(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.d.promptStallOverride = 100 * time.Millisecond
	for _, screen := range []string{
		"› a draft\r\n  ? for shortcuts",
		"› 1. Yes\r\n  2. No\r\nPress enter to confirm or esc to cancel",
		"• Working (2s • esc to interrupt)\r\n›\r\n  ? for shortcuts",
		"Settings",
	} {
		paintPane(t, p.pty, screen)
		_, err := p.d.verbSendText(&connState{}, mustJSON(map[string]any{
			"session": "proof", "window": p.window, "text": "work", "submit": true, "wait": true,
		}))
		if err == nil || err.Code != ErrVerbAgentBlocked {
			t.Errorf("screen %q: %v", screen, err)
		}
	}
	if got := p.received(); got != "" {
		t.Fatalf("typed %q into an occupied pane", got)
	}
}

func TestCheckedSendIgnoresThePasteEcho(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.d.promptStallOverride = 100 * time.Millisecond
	proof, verr := p.d.agentTyping(&connState{}, p.sess, p.window, inputSubmit, false)
	if verr != nil {
		t.Fatal(verr)
	}
	gate := p.d.newPromptGate(p.sess, p.window)
	ctx := withSubmitGuard(p.d.ctx, func() *verbError {
		paintPane(t, p.pty, "› test prompt\r\n  ? for shortcuts")
		p.sess.stateMu.Lock()
		i, _ := findWindowStateIndex(p.sess.state.Windows, p.window)
		w := &p.sess.state.Windows[i]
		w.AgentState, w.AgentStateAt = AgentStateWorking, time.Now().UnixNano()
		claim := p.sess.agentClaims[p.window]
		claim.source = AgentSourceDetect
		p.sess.setAgentClaim(p.window, claim)
		p.sess.stateMu.Unlock()
		return p.d.typingLost(p.sess, p.window, proof)
	})
	id := p.d.notePrompt(p.sess, p.window, "test prompt")
	at, err := submitPrompt(ctx, p.pty, "test prompt", p.d.inputProfileFor(p.sess, p.window))
	if err != nil {
		t.Fatal(err)
	}
	gate.markSubmitted(at)
	verr = p.d.confirmPrompt(p.sess, proof, gate, id)
	if verr == nil || verr.Code != ErrVerbPromptStalled || !strings.Contains(verr.Message, "contains text") {
		t.Errorf("the agent still holds the draft after Enter, got %q, %v", gate.taken, verr)
	}
	eventually(t, "one paste and one Enter", time.Second, func() bool {
		return p.received() == bracketedPasteStart+"test prompt"+bracketedPasteEnd+"\r"
	})
}

func TestCheckedSendNeedsBracketsForMultilineInput(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.d.promptStallOverride = 100 * time.Millisecond
	paintPane(t, p.pty, "\x1b[?2004l›\r\n  ? for shortcuts")
	_, err := p.d.verbSendText(&connState{}, mustJSON(map[string]any{
		"session": "proof", "window": p.window, "text": "first\r\nsecond", "submit": true, "wait": true,
	}))
	if err == nil || err.Code != ErrVerbAgentBlocked || !strings.Contains(err.Message, "bracketed paste") || p.received() != "" {
		t.Fatalf("unbracketed input %q, error %v", p.received(), err)
	}
}
