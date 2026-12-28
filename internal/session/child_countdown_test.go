package session

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestClaudeApprovalCountdownMail(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	clock := newStepClock(f.d, f.sess)
	pty := f.sess.GetPTY(ptyIDOfWindow(t, f.sess, f.window))
	for seconds := 100; seconds >= 0; seconds-- {
		screen := countdownScreen(seconds)
		paintPane(t, pty, screen)
		f.d.childWaitLook(f.window)
		if seconds == 100 {
			clock.step(childUnreadAfter)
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
	f.d.childWaitEnded(f.window, "it is working", nil)
	got := f.mailOf(2)
	if len(got) != 2 || !strings.Contains(got[1].Text, "ended") {
		t.Fatalf("want one notification and one end message, got %+v", got)
	}
}

func countdownScreen(seconds int) string {
	return fmt.Sprintf("────────────\r\n Bash command\r\n   go test ./...\r\n Claude Code will automatically block this request in %d:%02d\r\n Do you want to proceed?\r\n ❯ 1. Yes\r\n   2. Yes, allow all edits during this session\r\n   3. No, and tell Claude what to do differently (esc)\r\n", seconds/60, seconds%60)
}

func TestClaudeApprovalCountdownEndsBeforeZero(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	clock := newStepClock(f.d, f.sess)
	pty := f.sess.GetPTY(ptyIDOfWindow(t, f.sess, f.window))
	paintPane(t, pty, countdownScreen(75))
	f.d.childWaitLook(f.window)
	clock.step(childUnreadAfter)
	f.mailOf(1)
	ev := SessionEvent{Type: EventAgentState, Window: f.window, State: AgentStateWorking.Name()}
	f.d.noteChildWaitEvent(ev)
	f.d.noteChildWaitEvent(ev)
	clock.step(childEndSettle - 3*time.Second)
	time.Sleep(100 * time.Millisecond)
	if got := f.leadMail(); len(got) != 1 {
		t.Fatalf("the lead hears of the end before the prompt is surely gone: %+v", got)
	}
	clock.step(3 * time.Second)
	got := f.mailOf(2)
	if len(got) != 2 || !strings.Contains(got[1].Text, "ended") || strings.Contains(got[1].Text, "blocked") {
		t.Fatalf("want one end message without guessing the answer: %+v", got)
	}
}

// TestClaudeApprovalCountdownEndsWithAReport ends the wait the way a hook does,
// under the state lock of the session that also holds the lead.
//
// Negative control: with endApprovalMail called without go in childWaitEnded,
// the report never returns and every later read of the session waits.
func TestClaudeApprovalCountdownEndsWithAReport(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	clock := newStepClock(f.d, f.sess)
	pty := f.sess.GetPTY(ptyIDOfWindow(t, f.sess, f.window))
	paintPane(t, pty, countdownScreen(75))
	f.d.childWaitLook(f.window)
	clock.step(childUnreadAfter)
	f.mailOf(1)
	done := make(chan error, 1)
	go func() {
		_, _, err := f.sess.ApplyAgentReport(f.window, AgentReport{State: AgentStateWorking, Harness: "claude-code", Source: AgentSourceReport})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second * testDeadlineScale):
		t.Fatal("the report did not return: the session waits for its own lock")
	}
	eventually(t, "the wait pauses", 5*time.Second, func() bool { return !f.d.childWaits.holds(f.window) })
	clock.step(childEndSettle)
	if got := f.mailOf(2); !strings.Contains(got[1].Text, "ended") {
		t.Fatalf("want the end message, got %+v", got[1])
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
