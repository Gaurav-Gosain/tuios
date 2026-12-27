package session

import (
	"strings"
	"testing"
	"time"
)

func TestDraftWaitOnFirstSend(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+strings.Replace(proofClaudeBox, "❯", "❯ h", 1)+"cat > \"$out\"\n")
	p.typed("h")
	out, err := p.d.sendAgentMessage(nil, sendAgentMessageParams{Session: "proof", To: p.window, Text: "first"}, false)
	if err != nil {
		t.Fatal(err)
	}
	wait, ok := out["wait"].(*AgentWait)
	if !ok || wait.Code != "prompt_box_text" || wait.Since <= 0 {
		t.Fatalf("missing draft wait: %v", out)
	}
	eventually(t, "the queue records the wait", 5*time.Second, func() bool { return p.d.queue.draftWait(p.window) != nil })
}
