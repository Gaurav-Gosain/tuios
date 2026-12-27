package session

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestNewsOfRunningCommand follows one command until it runs too long. The
// clock of the test has no monotonic reading, so each check stands one second
// past the minute.
func TestNewsOfRunningCommand(t *testing.T) {
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1, AgentStallTimeout: -1})
	s, lead, id := twoWindowSession(t, d, "crew")
	ref := PaneRef{Session: s.Name(), Window: lead}
	s.setAgentParent(id, &agentParent{ref: ref, link: AgentLink{Root: ref, Depth: 1}})
	agentInPane(t, d, s, id, "claude", "sleep 600\n")
	ptyID := ptyIDOfWindow(t, s, id)
	info, ok := d.foregroundResolver(s)(ptyID)
	if !ok || info.group == nil {
		t.Skip("no foreground group")
	}
	eventually(t, "the command is running", 5*time.Second, func() bool { return commandInGroup(info, "sleep 600", info.pid) })
	if _, _, err := s.ApplyAgentReport(id, AgentReport{State: AgentStateWorking, Harness: "claude-code", SessionID: "outer", HarnessPID: info.pid, HarnessIsCaller: true}); err != nil {
		t.Fatal(err)
	}
	backdateAgentClaim(t, s, id, 90*time.Minute)
	start := time.Now().Add(-89 * time.Minute)
	activity := func(kind string, at time.Time) {
		ok := true
		d.activity.add(s.ID, s.Name(), id, AgentActivityEntry{Kind: kind, OK: &ok, Tool: "Bash", Target: "sleep 600", At: at.UnixNano(), recorded: quietTick(at)}, true)
	}
	activity(ActivityTool, start.Add(-30*time.Minute))
	activity(ActivityToolDone, start.Add(-10*time.Minute))
	activity(ActivityTool, start)
	inbox := &endedCrew{t: t, d: d, c: dialVerb(t, sp), sess: s, lead: lead}
	var clock atomic.Int64
	d.clock = &waitClock{now: func() time.Time { return time.Unix(0, clock.Load()) }}
	check := func(age time.Duration, want string) {
		t.Helper()
		now := start.Add(age + time.Second)
		clock.Store(now.UnixNano())
		d.checkSilent(s, now, 10*time.Minute)
		row := detectionRow(t, sp, "list-agents", s.Name(), id)
		log := result(t, callP(inbox.c, t, "agent-activity", map[string]any{"session": s.Name(), "window": id, "recap": true}))
		if row["state"] != "working" || row["running"] != want || log["running"] != want {
			t.Errorf("after %s: state %v, list %v, activity %v", age, row["state"], row["running"], log["running"])
		}
		d.flushAgentEnds()
		if got := inbox.mail(); len(got) != 0 {
			t.Fatalf("premature warning after %s: %v", age, got)
		}
	}
	check(12*time.Minute, "runs sleep 600 for 12 minutes")
	check(35*time.Minute, "runs sleep 600 for 35 minutes")
	progress := start.Add(70*time.Minute - time.Second)
	body := `{"type":"assistant","timestamp":"` + progress.Format(time.RFC3339Nano) + `","message":{"role":"assistant","stop_reason":"tool_use","content":[{"type":"text","text":"The tests are running."}]}}` + "\n"
	path := writeTranscript(t, t.TempDir(), "outer.jsonl", body)
	if err := s.JoinAgentTranscriptAs(id, "claude-code", "claude-code-jsonl", path, true); err != nil {
		t.Fatal(err)
	}
	check(70*time.Minute, "runs sleep 600 for 70 minutes")
	now := start.Add(81*time.Minute + time.Second)
	clock.Store(now.UnixNano())
	d.checkSilent(s, now, 10*time.Minute)
	d.flushAgentEnds()
	if got := inbox.mail(); len(got) != 1 || !strings.Contains(got[0].Text, "sleep 600") {
		t.Fatalf("no warning about an overdue command: %v", got)
	}
	row := detectionRow(t, sp, "list-agents", s.Name(), id)
	log := result(t, callP(inbox.c, t, "agent-activity", map[string]any{"session": s.Name(), "window": id, "recap": true}))
	recap, _ := log["recap"].(map[string]any)
	if row["state"] != "unknown" || log["state"] != row["state"] || recap["state"] != row["state"] || log["running"] != "runs sleep 600 for 81 minutes" {
		t.Errorf("state after timeout: list %v, log %v, recap %v, command %v", row["state"], log["state"], recap["state"], log["running"])
	}
	activity(ActivityToolDone, now)
	row = detectionRow(t, sp, "list-agents", s.Name(), id)
	if row["running"] != nil {
		t.Errorf("a finished tool is still current: %v", row)
	}
}

func TestNewsOfDetectedCommand(t *testing.T) {
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1, AgentStallTimeout: -1})
	s := makeSessionWithWindow(t, d, "crew")
	w := s.GetState().Windows[0]
	agentInPane(t, d, s, w.ID, "codex", "sleep 600\n")
	info, ok := d.foregroundResolver(s)(w.PTYID)
	if !ok || info.group == nil {
		t.Skip("no foreground group")
	}
	eventually(t, "the command is running", 5*time.Second, func() bool { return commandInGroup(info, "sleep 600", info.pid) })
	owner := readHarnessProc(info.pid)
	if !owner.timed {
		t.Skip("no process start time")
	}
	if _, _, err := s.ApplyAgentReport(w.ID, AgentReport{State: AgentStateWorking, Harness: "codex"}); err != nil {
		t.Fatal(err)
	}
	backdateAgentClaim(t, s, w.ID, 13*time.Minute)
	now := time.Now()
	at := now.Add(-12 * time.Minute)
	d.activity.add(s.ID, s.Name(), w.ID, AgentActivityEntry{Kind: ActivityTool, Tool: "exec_command", Target: "sleep 600", At: at.UnixNano(), recorded: quietTick(at)}, true)
	for _, start := range []uint64{owner.start - 1, owner.start} {
		s.stateMu.Lock()
		s.state.Windows[0].AgentFlags = &KeptFlags{PID: info.pid, Start: start, Harness: "codex"}
		s.stateMu.Unlock()
		got := d.scanQuietPane(s, w.PTYID, quietTick(now.Add(-10*time.Minute)))
		if got != (start == owner.start) {
			t.Errorf("process start %d, want %d, accepted %t", start, owner.start, got)
		}
	}
	d.checkSilent(s, now, 10*time.Minute)
	row := detectionRow(t, sp, "list-agents", s.Name(), w.ID)
	if row["state"] != "working" || row["running"] != "runs sleep 600 for 12 minutes" {
		t.Errorf("missing command with detected owner: %v", row)
	}
	report := func(state AgentState) {
		t.Helper()
		if _, _, err := s.ApplyAgentReport(w.ID, AgentReport{State: state, Harness: "codex", Message: "refresh"}); err != nil {
			t.Fatal(err)
		}
	}
	report(AgentStateWorking)
	if refreshed := detectionRow(t, sp, "list-agents", s.Name(), w.ID); refreshed["running"] != row["running"] {
		t.Errorf("a working report lost a running command: %v", refreshed["running"])
	}
	report(AgentStateDone)
	report(AgentStateWorking)
	if next := detectionRow(t, sp, "list-agents", s.Name(), w.ID); next["running"] != nil {
		t.Errorf("a new turn inherited a command: %v", next["running"])
	}
}

func TestNewsCommandMedian(t *testing.T) {
	a := newActivityStore(nil)
	yes, no := true, false
	start := time.Now()
	for i, ok := range []*bool{&yes, &yes, &no, nil} {
		add := func(kind string, at time.Time) {
			a.add("crew", "crew", "worker", AgentActivityEntry{Kind: kind, Tool: "Bash", Target: "make test", OK: ok, At: at.UnixNano(), recorded: quietTick(at)}, true)
		}
		add(ActivityTool, start)
		add(ActivityToolDone, start.Add(time.Duration(1+i)*10*time.Minute))
		start = start.Add(time.Hour)
	}
	if got := a.usualCommandTime("crew", "worker", "make test"); got != 15*time.Minute {
		t.Fatalf("usual duration: %v", got)
	}
}
