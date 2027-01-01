package session

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDraftDuringDeliveryHold(t *testing.T) {
	for _, change := range []string{"key", "draft", "question"} {
		t.Run(change, func(t *testing.T) {
			p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
			p.d.promptStallOverride = 100 * time.Millisecond
			release := sync.OnceFunc(p.pty.deliveryHold.take())
			defer release()
			finished := make(chan string, 1)
			go func() {
				status, _, _, _ := p.d.typePromptWhile(p.sess, p.window, []string{"test mail"}, nil, inputMail)
				finished <- status
			}()
			eventually(t, "first empty box check", time.Second, p.pty.ownsText)
			switch change {
			case "key":
				p.pty.noteHumanKey([]byte("x"))
			case "draft":
				paintPane(t, p.pty, "› a draft\r\n  ? for shortcuts")
			case "question":
				paintPane(t, p.pty, recordedPane(t, "codex-question", 0))
			}
			release()
			if status := <-finished; status != PromptNotSent || p.received() != "" {
				t.Fatalf("after %s: status %s, input %q", change, status, p.received())
			}
		})
	}
}

func TestCheckedSendDuringDeliveryHold(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.d.promptStallOverride = 100 * time.Millisecond
	release := sync.OnceFunc(p.pty.deliveryHold.take())
	defer release()
	params := mustJSON(map[string]any{"session": "proof", "window": p.window, "text": "prompt", "submit": true, "wait": true})
	finished := make(chan *verbError, 1)
	go func() {
		_, err := p.d.verbSendText(&connState{}, params)
		finished <- err
	}()
	eventually(t, "first empty box check", time.Second, aSenderWaitsForTheHold)
	paintPane(t, p.pty, "› a draft\r\n  ? for shortcuts")
	release()
	if err := <-finished; err == nil || err.Code != ErrVerbAgentBlocked || p.received() != "" || len(p.d.queue.sent.typedInto(p.window)) != 0 {
		t.Fatalf("input %q, error %v", p.received(), err)
	}
}

// TestPasteDoesNotSubmitADifferentDraft: other letters in the box hold Enter.
// The same letters in another layout, or a part of them, do not.
func TestPasteDoesNotSubmitADifferentDraft(t *testing.T) {
	row := strings.Repeat("abc", 24)
	suffix := strings.Repeat(" abc", 18)
	for _, tc := range []struct {
		name, text, draft string
		submit            bool
	}{
		{"different", "next", "another draft", false},
		{"short", "next", "ne", true},
		{"short split", "next", "ne\\r\\n  xt", true},
		{"short split with suffix", "next" + suffix, "ne\\r\\n  xt" + suffix, true},
		{"early word break", "go now" + suffix, "go\\r\\n  now" + suffix, true},
		{"word wrap", row + " next item", row + "\\r\\n  next item", true},
		{"short prefix", row + row, "ab", true},
		{"blank paragraph", "first\n\nsecond", "first\\r\\n\\r\\n  second", true},
		{"missing blank", "first\n\nsecond", "first\\r\\n  second", true},
		{"extra blank", "first\nsecond", "first\\r\\n\\r\\n  second", true},
		{"different wrapped", "next", "another draft\\r\\n  second line", false},
		{"same first line", "first\nsecond", "first\\r\\n  second", true},
		{"changed second line", "first\nsecond", "first\\r\\n  changed", false},
		{"extra line", "next", "next\\r\\n  changed", false},
		{"wrong count", strings.Repeat("abc", 800), "[Pasted Content 1200 chars]", true},
		{"long changed", strings.Repeat("abc", 800), "another draft", false},
		{"matching", "next", "next", true},
		{"wrapped", row + row, row + "\\r\\n  " + row, true},
		{"summary", strings.Repeat("abc", 800), "[Pasted Content 2400 chars]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newMailPane(t, "codex", "codex", "stty raw -echo\n"+submitCodexBox+
				"IFS= read -r -d '~' start; IFS= read -r -d '~' line\nprintf '%s~%s~' \"$start\" \"$line\" > \"$out\"\n"+
				"printf '\\033[2J\\033[H› "+tc.draft+"\\r\\n  ? for shortcuts'\ncat >> \"$out\"; :\n")
			p.d.promptStallOverride = 100 * time.Millisecond
			_, err := p.d.verbSendText(&connState{}, mustJSON(map[string]any{
				"session": "proof", "window": p.window, "text": tc.text, "submit": true, "wait": true,
			}))
			want, code := bracketedPasteStart+tc.text+bracketedPasteEnd, ErrVerbAgentBlocked
			if tc.submit {
				want, code = want+"\r", ErrVerbPromptStalled
			}
			if err == nil || err.Code != code {
				t.Fatalf("error %v, want %s", err, code)
			}
			if tc.submit {
				eventually(t, "the program writes Enter to its file", 2*time.Second, func() bool { return len(p.received()) >= len(want) })
			}
			if got := p.received(); got != want {
				t.Fatalf("input %d bytes, want %d", len(got), len(want))
			}
		})
	}
}

func TestMailDoesNotSubmitADifferentDraft(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+proofClaudeBox+
		"IFS= read -r -d '~' start; IFS= read -r -d '~' line\nprintf '%s~%s~' \"$start\" \"$line\" > \"$out\"\n"+
		"printf '\\033[2J\\033[H"+proofBox+"\\r\\n❯ another draft\\r\\n"+proofBox+"'\ncat >> \"$out\"; :\n")
	p.d.promptStallOverride = 150 * time.Millisecond
	p.mail("keep this unread")
	eventually(t, "the notice stalled", 3*time.Second, func() bool {
		p.d.queue.mu.Lock()
		defer p.d.queue.mu.Unlock()
		pq := p.d.queue.panes[p.window]
		return pq != nil && len(pq.entries) > 0 && pq.entries[0].state == queueStalled
	})
	p.waiting(t)
	if got := p.received(); !strings.Contains(got, "keep this unread") || strings.Contains(got, "\r") {
		t.Fatalf("mail on a different draft: %q", got)
	}
}

func TestOmpBandBeforeEnter(t *testing.T) {
	checkOmpEcho(t, "omp-band", "")
	t.Run("literal border", func(t *testing.T) {
		checkOmpEcho(t, "omp-band", " ─╯")
	})
}

func TestOmpBoxBeforeEnter(t *testing.T) {
	checkOmpEcho(t, "omp-box", "")
}

func checkOmpEcho(t *testing.T, layout, suffix string) {
	t.Helper()
	empty := recordedPane(t, layout, 1)
	draft := recordedPane(t, layout, 2) + suffix
	for _, tc := range []struct {
		name, text string
		submit     bool
	}{
		{"match", "fix the flaky test" + suffix, true},
		{"different", "next", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := recordedAgent(t, "omp")
			p.d.promptStallOverride = 100 * time.Millisecond
			if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: "omp"}); err != nil || !ok {
				t.Fatalf("idle report: %v %v", ok, err)
			}
			paintPane(t, p.pty, empty)
			params := mustJSON(map[string]any{"session": "proof", "window": p.window, "text": tc.text, "submit": true, "wait": true})
			finished := make(chan *verbError, 1)
			go func() {
				_, err := p.d.verbSendText(&connState{}, params)
				finished <- err
			}()
			want := bracketedPasteStart + tc.text + bracketedPasteEnd
			eventually(t, "the prompt is pasted", 2*time.Second, func() bool { return p.received() == want })
			paintPane(t, p.pty, draft)
			code := ErrVerbAgentBlocked
			if tc.submit {
				want, code = want+"\r", ErrVerbPromptStalled
			}
			if err := <-finished; err == nil || err.Code != code {
				t.Fatalf("want %s, got %v", code, err)
			}
			eventually(t, "the program reads the whole input", 2*time.Second, func() bool { return p.received() == want })
		})
	}
}
