package session

import (
	"fmt"
	"strings"
	"testing"
)

func TestClaudeApprovalCountdownMail(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	pty := f.sess.GetPTY(ptyIDOfWindow(t, f.sess, f.window))
	for seconds := 100; seconds >= 0; seconds-- {
		screen := countdownScreen(seconds)
		paintPane(t, pty, screen)
		f.d.childWaitLook(f.window)
		if seconds == 100 {
			body := f.mailOf(1)[0].Text
			if !strings.Contains(body, "Claude Code automatically blocks") || !strings.Contains(body, "1:40") {
				t.Errorf("missing automatic block time: %q", body)
			}
		}
		if n := len(f.leadMail()); seconds > 0 && n != 1 {
			t.Fatalf("%d seconds left: got %d messages for one approval", seconds, n)
		}
	}
	f.d.childWaitLook(f.window)
	f.d.childWaitEnded(f.window, "it is working")
	got := f.leadMail()
	if len(got) != 2 || !strings.Contains(got[1].Text, "ended") {
		t.Fatalf("want one notification and one end message, got %+v", got)
	}
}

func countdownScreen(seconds int) string {
	return fmt.Sprintf("────────────\r\n Bash command\r\n   go test ./...\r\n Claude Code will automatically block this request in %d:%02d\r\n Do you want to proceed?\r\n ❯ 1. Yes\r\n   2. Yes, allow all edits during this session\r\n   3. No, and tell Claude what to do differently (esc)\r\n", seconds/60, seconds%60)
}

func TestClaudeApprovalCountdownEndsBeforeZero(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	pty := f.sess.GetPTY(ptyIDOfWindow(t, f.sess, f.window))
	paintPane(t, pty, countdownScreen(75))
	f.d.childWaitLook(f.window)
	f.mailOf(1)
	ev := SessionEvent{Type: EventAgentState, Window: f.window, State: AgentStateWorking.Name()}
	f.d.noteChildWaitEvent(ev)
	f.d.noteChildWaitEvent(ev)
	got := f.leadMail()
	if len(got) != 2 || !strings.Contains(got[1].Text, "ended") || strings.Contains(got[1].Text, "blocked") {
		t.Fatalf("want one end message without guessing the answer: %+v", got)
	}
}

func TestClaudeApprovalCountdownKeepsOtherNumbers(t *testing.T) {
	w := WindowState{AgentHarness: "claude-code", AgentState: AgentStateNeedsInput, AgentKind: "approval"}
	line := "sleep 90\nClaude Code will automatically block this\nrequest in 1:40\n1. Yes"
	key, clock := approvalClock(w, line)
	if clock != "1:40" || !strings.Contains(key, "sleep 90") || !strings.Contains(key, "1. Yes") {
		t.Fatalf("key %q, timer %q", key, clock)
	}
	for _, pair := range [][2]string{{"90", "91"}, {"1. Yes", "2. Yes"}} {
		changed, _ := approvalClock(w, strings.Replace(line, pair[0], pair[1], 1))
		if changed == key {
			t.Errorf("lost change from %s to %s", pair[0], pair[1])
		}
	}
	for _, other := range []string{"Meet at 1:40", "will automatically block this request in 1:72"} {
		if got, clock := approvalClock(w, other); got != other || clock != "" {
			t.Errorf("changed %q", other)
		}
	}
	w.AgentHarness = "codex"
	if got, clock := approvalClock(w, line); got != line || clock != "" {
		t.Error("changed another harness's prompt")
	}
}
