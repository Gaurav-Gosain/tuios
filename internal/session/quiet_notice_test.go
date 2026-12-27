package session

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func attentionOf(d *Daemon, window string) (out []AttentionItem) {
	d.attention.mu.Lock()
	defer d.attention.mu.Unlock()
	for _, it := range d.attention.items {
		if it.Window == window {
			out = append(out, *it)
		}
	}
	return out
}

// TestMailBehindAHalfTypedLineAlarmsNobody: the person left half a line in the
// box of an agent and mail comes. Ten minutes pass. The Inbox holds a quiet
// notice at most, and the mail is typed when the box is free.
//
// Negative control: with AttentionQuestion in openNotice, the person is asked.
func TestMailBehindAHalfTypedLineAlarmsNobody(t *testing.T) {
	free := filepath.Join(t.TempDir(), "free")
	half := strings.Replace(proofClaudeBox, "❯", "❯ fix the", 1)
	p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+half+
		"(while [ ! -e "+free+" ]; do sleep 0.02; done\n"+proofClaudeBox+") &\ncat > \"$out\"\n")
	p.typed("fix the")
	p.mail("the build is green")
	eventually(t, "the draft holds the mail", 5*time.Second, func() bool { return p.d.queue.draftHeld(p.window) })
	p.d.surfaceDraft(p.window)
	for _, it := range attentionOf(p.d, p.window) {
		if it.Kind != AttentionNotice || it.NeedsYou() {
			t.Errorf("the person is alarmed: %s %q", it.Kind, it.Summary)
		}
	}
	if got := p.received(); got != "" {
		t.Fatalf("the agent took %q over the half line", got)
	}
	if err := os.WriteFile(free, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the mail arrives", 10*time.Second, func() bool { return strings.HasSuffix(p.received(), "\r") })
	eventually(t, "the notice leaves before the agent accepts the mail", 2*time.Second, func() bool { return len(attentionOf(p.d, p.window)) == 0 })
}

// TestTextThatTuiosTypedIsSentOn: the agent swallows Enter, so the text that
// tuios typed stays in its box. tuios sends Enter again, by itself or when the
// agent rests after its next turn, and the person hears nothing.
//
// Negative control: with own always false in readDraftGate, the text stays.
func TestTextThatTuiosTypedIsSentOn(t *testing.T) {
	for _, enters := range []int{2, 3} {
		t.Run(strconv.Itoa(enters), func(t *testing.T) {
			full := strings.Replace(proofClaudeBox, "❯", "❯ run the tests", 1)
			d, _, c, b, _, got := startQueueClaudeStandIn(t, "stty raw -echo\n"+proofClaudeBox+
				"(while ! grep -q tests \"$out\" 2> /dev/null; do sleep 0.02; done\n"+full+
				"while [ \"$(tr -cd '\\r' < \"$out\" | wc -c)\" -lt "+strconv.Itoa(enters)+" ]; do sleep 0.02; done\n"+
				proofClaudeBox+") &\ncat > \"$out\"\n")
			result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "run the tests"}))
			sent := func(n int) func() bool {
				return func() bool {
					data, _ := os.ReadFile(got)
					return strings.Count(string(data), "\r") >= n
				}
			}
			eventually(t, "Enter goes again", 10*time.Second, sent(2))
			if enters > 2 {
				eventually(t, "the prompt stalls", 5*time.Second, func() bool {
					e := queuedEntries(t, c, b)
					return len(e) == 1 && e[0]["state"] == queueStalled
				})
				setAgentState(t, c, "work", b, "working", "", "")
				setAgentState(t, c, "work", b, "done", "", "")
				eventually(t, "Enter goes when the agent rests", 10*time.Second, sent(enters))
			}
			setAgentState(t, c, "work", b, "working", "", "")
			setAgentState(t, c, "work", b, "done", "", "")
			eventually(t, "the queue is empty", 10*time.Second, func() bool { return d.queue.count(b) == 0 })
			data, _ := os.ReadFile(got)
			if n := strings.Count(string(data), "run the tests"); n != 1 {
				t.Errorf("the text was typed %d times", n)
			}
			for _, it := range attentionOf(d, b) {
				if it.NeedsYou() || it.Kind == AttentionNotice {
					t.Errorf("the person is told: %s %q", it.Kind, it.Summary)
				}
			}
		})
	}
}

// TestAFinishSaysWhoAskedForIt: a finished turn carries talked only when the
// person sent the last prompt.
//
// Negative control: with the talked line cut from noteAgentTurnsLocked, no
// finish carries it.
func TestAFinishSaysWhoAskedForIt(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+proofClaudeBox+"cat > \"$out\"\n")
	turn := func() AttentionItem {
		t.Helper()
		for _, state := range []AgentState{AgentStateWorking, AgentStateDone} {
			if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: state, Source: AgentSourceReport, Harness: "claude-code"}); err != nil {
				t.Fatal(err)
			}
		}
		var it AttentionItem
		eventually(t, "the finish is in the Inbox", 5*time.Second, func() bool {
			for _, it = range attentionOf(p.d, p.window) {
				if it.Kind == AttentionFinished {
					return true
				}
			}
			return false
		})
		return it
	}
	p.typed("\r")
	if !turn().Talked {
		t.Error("the person sent the prompt and the finish does not say so")
	}
	p.mail("look at the build")
	eventually(t, "the mail arrives", 10*time.Second, func() bool { return strings.HasSuffix(p.received(), "\r") })
	if turn().Talked {
		t.Error("mail woke the agent and the finish says that the person asked")
	}
}

func TestQuotaResetIsQuiet(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	defer d.cancel()
	const message = "Codex was reset: 0% of the week used"
	d.usage.quotas.OnReset("Codex", message)
	items := attentionOf(d, "")
	if len(items) != 1 || items[0].Kind != AttentionNotice || items[0].NeedsYou() || items[0].Summary != message {
		t.Fatal(items)
	}
	d.notify.note(AttentionOpened, items[0])
	if len(d.notify.web.sent) != 0 || len(d.notify.queue) != 0 {
		t.Fatal("queued a push for a quota reset")
	}
	d.usage.quotas.OnReset("Codex", message)
	next := attentionOf(d, "")
	if len(next) != 1 || next[0].ID == items[0].ID || next[0].Since <= items[0].Since || !next[0].noPush {
		t.Fatalf("later reset reused the previous notice: %+v", next)
	}
}
