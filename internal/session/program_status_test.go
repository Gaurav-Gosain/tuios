package session

import (
	"testing"
	"time"
)

// TestProgramStatusAfterHookEnd checks that an auto-detected pane accepts idle
// from its program after a hook reports none, while an active hook keeps priority.
func TestProgramStatusAfterHookEnd(t *testing.T) {
	for _, state := range []AgentState{AgentStateNone, AgentStateWorking} {
		t.Run(state.Name(), func(t *testing.T) {
			sess, id := bareSessionWithWindow(t)
			ptyID := ptyIDOfWindow(t, sess, id)
			agent := newAgentMatcher(nil)
			running := fakeResolver(map[string]fakeProc{ptyID: {foregroundInfo{comm: "codex", argv: []string{"codex"}}, true}})
			sess.applyAgentDetection(running, agent.identifyDetail)
			if _, applied, err := sess.ApplyAgentReport(id, AgentReport{State: state, Source: AgentSourceReport, Harness: "codex"}); err != nil || !applied {
				t.Fatalf("hook report: applied=%v, err=%v", applied, err)
			}
			sess.yieldNoneClaim(id)
			_, applied, err := sess.ApplyAgentReport(id, AgentReport{State: AgentStateIdle, Source: AgentSourceProgram})
			if err != nil || applied != (state == AgentStateNone) {
				t.Fatalf("program report: applied=%v, err=%v", applied, err)
			}
			if state == AgentStateNone {
				sess.applyAgentDetection(running, agent.identifyDetail)
				if got := agentHarnessIDOf(t, sess, id); got != "codex" {
					t.Fatalf("harness = %q, want codex", got)
				}
				if got := agentStateOf(t, sess, id); got != AgentStateIdle {
					t.Fatalf("state = %q, want idle", got)
				}
			}
		})
	}
}

func feedProgramStatus(t *testing.T, pty *PTY, seq string) {
	t.Helper()
	feedVT(t, pty, seq)
	pty.flushProgramStatus()
}

// TestProgramStatusFromPaneClearsNeedsInputWithoutPromptHold is a regression
// test for OSC 7501 reports from a pane's own PTY (such as Antigravity CLI)
// latching promptHold when transitioning out of blocked/needs_input. Because
// applyProgramStatus left fromPane false, every subsequent OSC 7501 state
// carried promptHold forward and caused queue-prompt/send-text from sibling
// panes without the respond grant to be refused as an outside state change.
func TestProgramStatusFromPaneClearsNeedsInputWithoutPromptHold(t *testing.T) {
	d, sp, a1, a2, _ := scopeFixture(t)
	sess := d.manager.GetSession("a")
	attributeHarness(t, sess, a2, "antigravity")
	pty := sess.GetPTY(ptyIDOfWindow(t, sess, a2))

	feedProgramStatus(t, pty, "\x1b]7501;state=blocked:kind=permission:app=antigravity\x1b\\")
	eventually(t, "blocked OSC 7501 reaches needs_input", 5*time.Second, func() bool {
		return agentStateOf(t, sess, a2) == AgentStateNeedsInput
	})

	feedProgramStatus(t, pty, "\x1b]7501;state=working:app=antigravity\x1b\\")
	eventually(t, "working OSC 7501 clears needs_input", 5*time.Second, func() bool {
		return agentStateOf(t, sess, a2) == AgentStateWorking
	})
	if sess.agentClaimFor(a2).promptHold != 0 {
		t.Fatal("PTY OSC 7501 working after blocked latched promptHold")
	}

	feedProgramStatus(t, pty, "\x1b]7501;state=idle:app=antigravity\x1b\\")
	eventually(t, "idle OSC 7501 settles", 5*time.Second, func() bool {
		return agentStateOf(t, sess, a2) == AgentStateIdle
	})
	if sess.agentClaimFor(a2).promptHold != 0 {
		t.Fatal("PTY OSC 7501 idle after blocked latched promptHold")
	}

	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	c := dialVerb(t, sp)
	result(t, callP(c, t, "queue-prompt", map[string]any{"session": "a", "window": a2, "text": "hello"}))
	result(t, callP(c, t, "send-text", map[string]any{"session": "a", "window": a2, "text": "hi"}))
}

// TestReportProgramStatusVerbOriginHonorsPromptHold checks that
// report-program-status from inside the target pane clears needs_input without
// latching promptHold, while the same verb called from outside the pane still
// latches promptHold until the pane reports for itself.
func TestReportProgramStatusVerbOriginHonorsPromptHold(t *testing.T) {
	d, sp, a1, a2, _ := scopeFixture(t)
	sess := d.manager.GetSession("a")
	attributeHarness(t, sess, a2, "antigravity")
	pty := sess.GetPTY(ptyIDOfWindow(t, sess, a2))

	d.setApprovalPeer(func(*connState) (bool, string) { return true, a2 })
	own := dialVerb(t, sp)
	result(t, callP(own, t, "report-program-status", map[string]any{"report": "state=blocked:kind=permission:app=antigravity"}))
	eventually(t, "own report-program-status blocked", 5*time.Second, func() bool {
		return agentStateOf(t, sess, a2) == AgentStateNeedsInput
	})
	result(t, callP(own, t, "report-program-status", map[string]any{"report": "state=idle:app=antigravity"}))
	eventually(t, "own report-program-status idle", 5*time.Second, func() bool {
		return agentStateOf(t, sess, a2) == AgentStateIdle
	})
	if sess.agentClaimFor(a2).promptHold != 0 {
		t.Fatal("own-pane report-program-status latched promptHold")
	}

	feedProgramStatus(t, pty, "\x1b]7501;state=blocked:kind=permission:app=antigravity\x1b\\")
	eventually(t, "second blocked OSC 7501", 5*time.Second, func() bool {
		return agentStateOf(t, sess, a2) == AgentStateNeedsInput
	})
	d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	outside := dialVerb(t, sp)
	result(t, callP(outside, t, "report-program-status", map[string]any{"session": "a", "window": a2, "report": "state=idle:app=antigravity"}))
	eventually(t, "outside report-program-status idle", 5*time.Second, func() bool {
		return agentStateOf(t, sess, a2) == AgentStateIdle
	})
	if sess.agentClaimFor(a2).promptHold == 0 {
		t.Fatal("outside report-program-status failed to latch promptHold")
	}

	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	sibling := dialVerb(t, sp)
	wantForbidden(t, "queue-prompt after outside report-program-status", callP(sibling, t, "queue-prompt", map[string]any{"session": "a", "window": a2, "text": "hello"}))

	feedProgramStatus(t, pty, "\x1b]7501;state=working:app=antigravity\x1b\\")
	eventually(t, "PTY OSC 7501 clears latched promptHold", 5*time.Second, func() bool {
		return agentStateOf(t, sess, a2) == AgentStateWorking && sess.agentClaimFor(a2).promptHold == 0
	})
	result(t, callP(sibling, t, "queue-prompt", map[string]any{"session": "a", "window": a2, "text": "hello"}))
}

// TestARepeatedWorkingReportKeepsAnAgentThatWaitsOnItsJob: Antigravity reports
// working for as long as a background task runs. The screen says that it rests,
// and the same report sent again must not make it work. With no job on the
// screen the report counts.
func TestARepeatedWorkingReportKeepsAnAgentThatWaitsOnItsJob(t *testing.T) {
	for _, tc := range []struct {
		waits string
		want  AgentState
	}{{"1 background task", AgentStateIdle}, {"", AgentStateWorking}} {
		t.Run(tc.want.Name(), func(t *testing.T) {
			d, _, _, id, _ := scopeFixture(t)
			sess := d.manager.GetSession("a")
			pty := sess.GetPTY(ptyIDOfWindow(t, sess, id))
			attributeHarness(t, sess, id, "antigravity")
			sess.noteAgentWaitsOn(id, tc.waits)
			if _, applied, err := sess.ApplyAgentReport(id, AgentReport{State: AgentStateIdle, Source: AgentSourceScreen, Harness: "antigravity"}); err != nil || !applied {
				t.Fatalf("screen report: applied=%v, err=%v", applied, err)
			}
			feedProgramStatus(t, pty, "\x1b]7501;state=working:app=antigravity:msg=YWdhaW4=\x1b\\")
			eventually(t, "the report is recorded", 5*time.Second, func() bool {
				w, _ := findWindowState(sess.GetState(), id)
				return len(w.ProgramStatus) == 1
			})
			if tc.want == AgentStateWorking {
				eventually(t, "the report counts", 5*time.Second, func() bool { return agentStateOf(t, sess, id) == tc.want })
			}
			sess.applyProgramStatus(id, ptyIDOfWindow(t, sess, id), true, nil)
			if got := agentStateOf(t, sess, id); got != tc.want {
				t.Errorf("state = %q, want %q", got, tc.want)
			}
		})
	}
}
