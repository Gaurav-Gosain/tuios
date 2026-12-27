package session

import (
	"strings"
	"testing"
	"time"
)

func TestDraftHoldCountsMessages(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+strings.Replace(proofClaudeBox, "❯", "❯ h", 1)+"cat > \"$out\"\n")
	p.typed("h")
	p.mail("first")
	p.mail("second")
	eventually(t, "the draft holds mail", 5*time.Second, func() bool { return p.d.queue.draftHeld(p.window) })
	p.d.surfaceDraft(p.window)
	check := func(n int, summary string) bool {
		for _, it := range attentionOf(p.d, p.window) {
			if it.Kind == AttentionNotice && !it.NeedsYou() && it.Count == n && it.Summary == summary {
				return true
			}
		}
		return false
	}
	if !check(2, "Text in the prompt box holds 2 messages back.") {
		t.Fatalf("wrong notice %+v", attentionOf(p.d, p.window))
	}
	p.mail("third")
	eventually(t, "the count changes", 3*time.Second, func() bool { return check(3, "Text in the prompt box holds 3 messages back.") })
	if p.received() != "" {
		t.Fatal("the draft changed")
	}
}
