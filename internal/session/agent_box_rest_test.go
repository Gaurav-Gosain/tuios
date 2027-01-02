package session

import (
	"strings"
	"testing"
)

func piScreen(above, box string) string {
	rule := strings.Repeat("─", 78)
	rows := []string{" extend Pi.", "", " zebra lantern please", "", above, "", rule, box, rule, "~/work", "0.0%/128k (auto)                                                      (stub) m"}
	return strings.Join(rows, "\r\n") + "\r\n"
}

// TestPiRestsAtItsEmptyBox: pi has no rule for its rest, and its empty box with
// no working row says it. The rows are from pi 0.73.1. Before, only 30 seconds
// of silence said that pi waits, at the start and after each turn.
func TestPiRestsAtItsEmptyBox(t *testing.T) {
	reg := bundledRegistry(t)
	for _, tc := range []struct {
		name   string
		worked string
		typed  bool
		now    string
		rests  bool
	}{
		{name: "at the start", now: piScreen("", ""), rests: true},
		{name: "after a turn", worked: piScreen(" ⠋ Working...", ""), typed: true, now: piScreen("", ""), rests: true},
		{name: "after a turn that showed no working row", typed: true, now: piScreen("", "")},
		{name: "during a turn", now: piScreen(" ⠋ Working...", "")},
		{name: "while it makes the conversation shorter", worked: piScreen(" ⠋ Working...", ""), typed: true, now: piScreen(" ⠙ Compacting context... (escape to cancel)", "")},
		{name: "while it waits for the next try", worked: piScreen(" ⠋ Working...", ""), typed: true, now: piScreen(" ⠹ Retrying (1/3) in 2s... (escape to cancel)", "")},
		{name: "with a draft", now: piScreen("", "half a sentence")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess, winID := bareSessionWithSilentWindow(t)
			if _, _, err := sess.ApplyAgentReport(winID, AgentReport{State: AgentStateWorking, Source: AgentSourceDetect, Harness: "pi"}); err != nil {
				t.Fatal(err)
			}
			ptyID := sess.ListPTYIDs()[0]
			pty := sess.GetPTY(ptyID)
			paintPane(t, pty, "")
			sess.scanPaneForAgent(ptyID, reg)
			if tc.typed {
				pty.typedSeq.Add(1)
			}
			if tc.worked != "" {
				paintPane(t, pty, tc.worked)
				sess.scanPaneForAgent(ptyID, reg)
			}
			paintPane(t, pty, tc.now)
			sess.scanPaneForAgent(ptyID, reg)
			if got := sess.idle.pendingFor(winID); got != tc.rests {
				t.Fatalf("an empty box starts the wait for idle: %v, want %v", got, tc.rests)
			}
			if tc.rests && !waitForAgentState(t, sess, winID, AgentStateIdle, agentStartupGrace/2) {
				t.Errorf("pi still reads %v", agentStateOf(t, sess, winID))
			}
		})
	}
}

// TestOnlyAMeasuredBoxIsRest: an empty box alone says nothing for the other
// harnesses. Codex draws one while it still loads.
func TestOnlyAMeasuredBoxIsRest(t *testing.T) {
	reg := bundledRegistry(t)
	for _, id := range reg.IDs() {
		if got := reg.EmptyBoxIsRest(id); got != (id == "pi") {
			t.Errorf("EmptyBoxIsRest(%q) = %v", id, got)
		}
	}
	if reg.CanProveIdle("pi") {
		t.Error("pi can prove that it is idle, so a pi whose box tuios does not know is never ready")
	}
}
