package session

import (
	"strings"
	"testing"
	"time"
)

// TestClaudeBoxGetsEnter: Claude draws a no-break space after its prompt sign.
// The prompt of the caller gets its Enter there, and another draft does not.
func TestClaudeBoxGetsEnter(t *testing.T) {
	const nb = "\xc2\xa0"
	rule := strings.Repeat("─", 132)
	box := func(s string) string {
		return "● Ready.\r\n\r\n" + rule + "\r\n" + s + "\r\n" + rule + "\r\n  ? for shortcuts"
	}
	long := strings.TrimSpace(strings.Repeat("please look at the build ", 12))
	for _, tc := range []struct{ name, empty, text, draft string }{
		{"short", "❯" + nb, "say hello", "❯" + nb + "say hello"},
		{"lines", "❯" + nb, "one\ntwo", "❯" + nb + "one\r\n  two"},
		{"pasted", "❯" + nb, "a\nb\nc\nd\ne", "❯" + nb + "[Pasted text #1 +4 lines]"},
		{"wrap", "❯" + nb, long, "❯" + nb + long[:124] + "\r\n  " + strings.TrimSpace(long[124:])},
		{"other", "❯" + nb, "say hello", "❯" + nb + "other text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := recordedAgent(t, "claude")
			p.d.promptStallOverride = 350 * time.Millisecond
			paintPane(t, p.pty, box(tc.empty))
			if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: "claude-code"}); err != nil || !ok {
				t.Fatalf("idle: %v %v", ok, err)
			}
			finished := make(chan *verbError, 1)
			go func() {
				_, err := p.d.verbSendText(&connState{}, mustJSON(map[string]any{"session": "proof", "window": p.window, "text": tc.text, "submit": true, "wait": true}))
				finished <- err
			}()
			eventually(t, "paste", 2*time.Second, func() bool { return strings.Contains(p.received(), "\x1b[201~") })
			paintPane(t, p.pty, box(tc.draft))
			err := <-finished
			if got, want := strings.HasSuffix(p.received(), "\r"), tc.name != "other"; got != want {
				t.Fatalf("Enter sent: %v, want %v: %v", got, want, err)
			}
		})
	}
}
