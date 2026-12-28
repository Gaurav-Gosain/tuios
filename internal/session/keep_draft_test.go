package session

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestKeepDraft(t *testing.T) {
	for _, tc := range []struct{ name, hid, full, empty, keep, restore string }{
		{"claude", "claude-code", strings.Replace(proofClaudeBox, "❯", "❯ h", 1), proofClaudeBox, "\x13", "\x13"},
		{"codex", "codex", "printf '\\033[?2004h\\033[2J\\033[H› h\\r\\n  ? for shortcuts\\r\\n'\n", "printf '\\033[2J\\033[H›\\r\\n  ? for shortcuts\\r\\n'\n", "\x01\x0b", "\x19"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newMailPane(t, tc.name, tc.hid, "stty raw -echo\n"+tc.full+"(while [ ! -s \"$out\" ]; do sleep 0.02; done\n"+tc.empty+") &\ncat > \"$out\"\n")
			p.typed("h")
			p.mail("ready")
			eventually(t, "draft", 5*time.Second, func() bool { return p.d.queue.draftHeld(p.window) })
			p.d.surfaceDraft(p.window)
			items := attentionOf(p.d, p.window)
			if len(items) != 1 || !items[0].CanKeepDraft {
				t.Fatalf("no action: %+v", items)
			}
			press := func(nonce string) *verbError {
				_, err := p.d.verbKeepDraft(nil, []byte(fmt.Sprintf(`{"id":%q,"human_nonce":%q}`, items[0].ID, nonce)))
				return err
			}
			if err := press(""); err == nil || err.Code != ErrVerbNotHuman {
				t.Fatal(err)
			}
			if p.received() != "" {
				t.Fatal("a caller without a nonce typed")
			}
			tui := attachTUI(t, p.d.manager.SocketPath(), "proof")
			if err := press(tui.HumanNonce()); err != nil {
				t.Fatal(err)
			}
			if err := press(tui.HumanNonce()); err == nil {
				t.Fatal("replayed the action")
			}
			eventually(t, "the mail is submitted", 7*time.Second, func() bool { return strings.Contains(p.received(), "\r") })
			if !strings.HasPrefix(p.received(), tc.keep) {
				t.Fatalf("unexpected keys %q", p.received())
			}
			for _, state := range []AgentState{AgentStateWorking, AgentStateDone} {
				if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: state, Source: AgentSourceReport, Harness: tc.hid}); err != nil {
					t.Fatal(err)
				}
			}
			eventually(t, "the draft comes back", 6*time.Second, func() bool { return strings.HasSuffix(p.received(), "\r"+tc.restore) })
			if strings.Count(p.received(), "\r") != 1 {
				t.Fatal("extra Enter")
			}
		})
	}
}

func TestKeepDraftRefusesChangedInput(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+strings.Replace(proofClaudeBox, "❯", "❯ h", 1)+"cat > \"$out\"\n")
	p.typed("h")
	p.mail("first")
	eventually(t, "draft", 5*time.Second, func() bool { return p.d.queue.draftHeld(p.window) })
	p.d.surfaceDraft(p.window)
	items := attentionOf(p.d, p.window)
	if len(items) != 1 || !items[0].CanKeepDraft {
		t.Fatal(items)
	}
	sp := p.d.manager.SocketPath()
	tui := attachTUI(t, sp, "proof")
	c := dialVerb(t, sp)
	p.pty.noteHumanKey([]byte("i"))
	mustRefuse(t, callP(c, t, "keep-draft", map[string]any{"id": items[0].ID, "human_nonce": tui.HumanNonce()}), ErrVerbAgentBlocked, "the person typed again")
	if got := p.received(); got != "" {
		t.Fatalf("typed after the edit: %q", got)
	}
	eventually(t, "the offer follows the new text", 6*time.Second, func() bool {
		p.d.surfaceDraft(p.window)
		items = attentionOf(p.d, p.window)
		return len(items) == 1 && items[0].CanKeepDraft
	})
	if r := callP(c, t, "keep-draft", map[string]any{"id": items[0].ID, "human_nonce": tui.HumanNonce()}); r["error"] != nil {
		t.Fatalf("the offer did not follow the new text: %v", r["error"])
	}
}

func TestKeepDraftSaysWhereTheTextIs(t *testing.T) {
	full := "printf '\\033[?2004h\\033[2J\\033[H› h\\r\\n  ? for shortcuts\\r\\n'\n"
	p := newMailPane(t, "codex", "codex", "stty raw -echo\n"+full+"cat > \"$out\"\n")
	p.typed("h")
	p.mail("first")
	eventually(t, "draft", 5*time.Second, func() bool { return p.d.queue.draftHeld(p.window) })
	p.d.surfaceDraft(p.window)
	items := attentionOf(p.d, p.window)
	if len(items) != 1 || !items[0].CanKeepDraft {
		t.Fatal(items)
	}
	tui := attachTUI(t, p.d.manager.SocketPath(), "proof")
	if _, err := p.d.verbKeepDraft(nil, []byte(fmt.Sprintf(`{"id":%q,"human_nonce":%q}`, items[0].ID, tui.HumanNonce()))); err != nil {
		t.Fatal(err)
	}
	p.pty.noteHumanKey([]byte("i"))
	told := func() bool {
		for _, it := range attentionOf(p.d, p.window) {
			if it.Summary == keptDraftSummary && !it.NeedsYou() {
				return true
			}
		}
		return false
	}
	eventually(t, "the notice names the cut buffer", 3*time.Second, told)
	if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "codex"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if !told() {
		t.Fatal("the next turn closed the notice")
	}
	p.d.attention.closeWindow("proof", p.window)
	if told() {
		t.Fatal("the notice outlived its pane")
	}
}
