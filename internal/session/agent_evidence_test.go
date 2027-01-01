package session

import (
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

var detectionVerbs = []string{"get-agent-state", "explain-agent-detect", "list-agents"}

func detectionRow(t *testing.T, sp string, verb, session, windowID string) map[string]any {
	t.Helper()
	c := dialVerb(t, sp)
	params := `{"session":"` + session + `","window":"` + windowID + `"}`
	if verb == "list-agents" {
		params = `{"session":"` + session + `","all":true}`
	}
	res := result(t, c.call(t, `{"id":1,"verb":"`+verb+`","params":`+params+`}`))
	if verb != "list-agents" {
		return res
	}
	rows, _ := res["agents"].([]any)
	for _, r := range rows {
		row, _ := r.(map[string]any)
		if row["window_id"] == windowID {
			return row
		}
	}
	t.Fatalf("list-agents has no row for %s: %v", windowID, res)
	return nil
}

// TestEvidenceAgeUnderAFakeClock pins evidence_age_ms on the three detection
// verbs: it is the time since the state was last stamped, read against the
// daemon's clock, it grows while nothing new arrives, and a pane nothing ever
// set a state on has no age at all.
func TestEvidenceAgeUnderAFakeClock(t *testing.T) {
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	var now atomic.Int64
	d.clock = &waitClock{now: func() time.Time { return time.Unix(0, now.Load()) }}

	sess := makeSessionWithWindow(t, d, "age")
	winID := sess.GetState().Windows[0].ID

	now.Store(time.Now().UnixNano())
	for _, verb := range detectionVerbs {
		if age, present := detectionRow(t, sp, verb, "age", winID)["evidence_age_ms"]; !present || age != nil {
			t.Errorf("%s: a pane with no state has evidence_age_ms %v (present %v), want null", verb, age, present)
		}
	}

	if _, _, err := sess.ApplyAgentReport(winID, AgentReport{State: AgentStateUnknown}); err != nil {
		t.Fatal(err)
	}
	var stampedAt int64
	for _, w := range sess.GetState().Windows {
		if w.ID == winID {
			stampedAt = w.AgentStateAt
		}
	}
	if stampedAt == 0 {
		t.Fatal("the report stamped no AgentStateAt")
	}

	for _, elapsed := range []time.Duration{1500 * time.Millisecond, 4 * time.Second} {
		now.Store(stampedAt + int64(elapsed))
		for _, verb := range detectionVerbs {
			row := detectionRow(t, sp, verb, "age", winID)
			if got, want := row["evidence_age_ms"], float64(elapsed.Milliseconds()); got != want {
				t.Errorf("%s after %v: evidence_age_ms = %v, want %v", verb, elapsed, got, want)
			}
		}
	}

	now.Store(stampedAt - int64(time.Second))
	if got := detectionRow(t, sp, "get-agent-state", "age", winID)["evidence_age_ms"]; got != float64(0) {
		t.Errorf("a stamp in the future reads evidence_age_ms %v, want 0", got)
	}
}

// TestListAgentsNamesAHintedPaneHint pins the identity field on list-agents
// for the weakest tier: a pane whose process is not an agent and whose only
// evidence is TUIOS_AGENT in its environment reads identity hint, the same
// word get-agent-state uses.
func TestListAgentsNamesAHintedPaneHint(t *testing.T) {
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	sess := makeSessionWithWindow(t, d, "hinted")
	winID := sess.GetState().Windows[0].ID
	ptyID := ptyIDOfWindow(t, sess, winID)

	wrapper := foregroundInfo{
		comm: "docker", argv: []string{"docker", "run", "-it", "box"}, pid: 42,
		hint: func() string { return "claude-code" },
	}
	resolve := fakeResolver(map[string]fakeProc{ptyID: {wrapper, true}})
	if n := sess.applyAgentDetection(resolve, d.agentMatcher.identifyDetail); n != 1 {
		t.Fatalf("detection changed %d windows, want 1", n)
	}

	for _, verb := range []string{"list-agents", "get-agent-state"} {
		row := detectionRow(t, sp, verb, "hinted", winID)
		if row["identity"] != "hint" || row["confidence"] != "strong" {
			t.Errorf("%s: identity %v confidence %v, want hint strong", verb, row["identity"], row["confidence"])
		}
	}
}

// TestEvidenceAgeFollowsOutputForAnInferredState: a pane the detector holds at
// working, which keeps printing, reads fresh. The detector's state is inferred
// from the pane, and output is the evidence the silence timer counts too, so
// the age runs from the later of the stamp and the last output. A state the
// agent reported itself keeps its own stamp, whatever the pane prints.
func TestEvidenceAgeFollowsOutputForAnInferredState(t *testing.T) {
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	var now atomic.Int64
	d.clock = &waitClock{now: func() time.Time { return time.Unix(0, now.Load()) }}
	sess := makeSessionWithWindow(t, d, "printing")
	winID := sess.GetState().Windows[0].ID
	ptyID := ptyIDOfWindow(t, sess, winID)
	pty := sess.GetPTY(ptyID)
	if pty == nil {
		t.Fatal("the window has no pty")
	}
	deadline := time.Now().Add(5 * time.Second)
	for last := int64(-1); ; {
		time.Sleep(300 * time.Millisecond)
		cur := pty.LastOutput()
		if cur != 0 && cur == last {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the pane's shell never went quiet")
		}
		last = cur
	}

	resolve := fakeResolver(map[string]fakeProc{ptyID: {foregroundInfo{comm: "claude", argv: []string{"claude"}}, true}})
	if n := sess.applyAgentDetection(resolve, d.agentMatcher.identifyDetail); n != 1 {
		t.Fatalf("detection changed %d windows, want 1", n)
	}
	stampOf := func() int64 {
		for _, w := range sess.GetState().Windows {
			if w.ID == winID {
				return w.AgentStateAt
			}
		}
		return 0
	}
	stampedAt := stampOf()
	if claim := sess.agentClaimFor(winID); claim.source != AgentSourceDetect || stampedAt == 0 {
		t.Fatalf("detection left source %q, stamp %d; want detect and a stamp", claim.source, stampedAt)
	}

	for _, elapsed := range []time.Duration{20 * time.Second, 35 * time.Second, 45 * time.Second} {
		at := stampedAt + int64(elapsed)
		pty.lastOutput.Store(at - int64(300*time.Millisecond))
		now.Store(at)
		for _, verb := range detectionVerbs {
			if got := detectionRow(t, sp, verb, "printing", winID)["evidence_age_ms"]; got != float64(300) {
				t.Errorf("%s %v after detection, output 300 ms ago: evidence_age_ms = %v, want 300", verb, elapsed, got)
			}
		}
	}

	if _, _, err := sess.ApplyAgentReport(winID, AgentReport{State: AgentStateWorking}); err != nil {
		t.Fatal(err)
	}
	reportedAt := stampOf()
	pty.lastOutput.Store(reportedAt + int64(9*time.Second))
	now.Store(reportedAt + int64(10*time.Second))
	if got := detectionRow(t, sp, "get-agent-state", "printing", winID)["evidence_age_ms"]; got != float64(10000) {
		t.Errorf("a reported state reads evidence_age_ms %v, want 10000 from the report", got)
	}
}

func TestStallChecksTheReportedTool(t *testing.T) {
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1, AgentStallTimeout: -1})
	s := makeSessionWithWindow(t, d, "work")
	id := s.GetState().Windows[0].ID
	agentInPane(t, d, s, id, "claude", "sleep 600\n")
	pty := s.GetPTY(ptyIDOfWindow(t, s, id))
	info, ok := d.foregroundResolver(s)(pty.ID)
	if !ok || info.group == nil {
		t.Skip("no foreground group")
	}
	eventually(t, "a child command", time.Second*5, func() bool { return commandInGroup(info, "sleep 600", info.pid) })
	scan := func() {
		s.applyStallHeuristic(time.Now(), time.Second, func(string) int64 { return 0 }, func(pid string) bool {
			return d.scanQuietPane(s, pid, time.Now().Add(-time.Second).UnixNano())
		})
	}
	for _, tc := range []struct {
		tool, target string
		finished     bool
		want         AgentState
	}{
		{"Bash", "sleep 600", false, AgentStateWorking},
		{"Bash", "sleep 700", false, AgentStateUnknown},
		{"Poll", "", false, AgentStateWorking},
		{"Poll", "", true, AgentStateUnknown},
	} {
		_, _, err := s.ApplyAgentReport(id, AgentReport{State: AgentStateWorking, Harness: "claude-code", SessionID: "outer", HarnessPID: info.pid, HarnessIsCaller: true})
		if err != nil {
			t.Fatal(err)
		}
		backdateAgentClaim(t, s, id, time.Minute)
		r := AgentActivityReport{Event: ActivityTool, Tool: tc.tool, Target: tc.target}
		d.recordAgentActivity(s, id, &r, AgentStateWorking)
		if tc.finished {
			r.Event = ActivityToolDone
			d.recordAgentActivity(s, id, &r, AgentStateWorking)
		}
		scan()
		row := detectionRow(t, sp, "list-agents", "work", id)
		if row["state"] != tc.want.Name() || (tc.want == AgentStateUnknown && row["reason"] != "no_output") {
			t.Errorf("%+v: got %s, reason %s", tc, row["state"], row["reason"])
		}
	}
}

func waitForOpenTranscript(t *testing.T, s *Session, id, path string) {
	t.Helper()
	pid := s.transcriptReporter(id).pid
	eventually(t, "the agent opens the transcript", 5*time.Second, func() bool { return hasConversationOpen(pid, path) })
}

func TestStallReadsAWaitFromTheTranscript(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("The test reads open files from procfs.")
	}
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1, AgentStallTimeout: -1})
	s := makeSessionWithWindow(t, d, "work")
	id := s.GetState().Windows[0].ID
	path := writeTranscript(t, t.TempDir(), convA+".jsonl", "")
	agentInPane(t, d, s, id, "claude", "exec 3<'"+path+"'\nsleep 600\n")
	waitForOpenTranscript(t, s, id, path)
	pid := s.transcriptReporter(id).pid
	began := time.Now().Add(-30 * time.Second)
	stamp := func(at time.Time) string { return at.UTC().Format("2006-01-02T15:04:05.000Z") }
	call := `{"type":"assistant","uuid":"a1","sessionId":"` + convA + `","timestamp":"` + stamp(began) + `","message":{"role":"assistant","content":[{"type":"tool_use","id":"p1","name":"Poll","input":{}}]}}` + "\n"
	done := `{"type":"user","uuid":"u1","parentUuid":"a1","sessionId":"` + convA + `","timestamp":"` + stamp(began.Add(time.Second)) + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"p1","content":"ok"}]}}` + "\n"
	pair := `{"type":"assistant","uuid":"a1","sessionId":"` + convA + `","timestamp":"` + stamp(began) + `","message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"r1","name":"REPL","input":{"code":"1"}}]}}` + "\n" +
		`{"type":"assistant","uuid":"a2","parentUuid":"a1","sessionId":"` + convA + `","timestamp":"` + stamp(began) + `","message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"p1","name":"Poll","input":{}}]}}` + "\n" +
		`{"type":"user","uuid":"u1","parentUuid":"a1","sessionId":"` + convA + `","timestamp":"` + stamp(began.Add(time.Second)) + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"r1","content":"ok"}]}}` + "\n"
	for _, tc := range []struct {
		body string
		want AgentState
	}{{call, AgentStateWorking}, {call + done, AgentStateUnknown}, {pair, AgentStateWorking}} {
		if _, _, err := s.ApplyAgentReport(id, AgentReport{State: AgentStateWorking, Harness: "claude-code", SessionID: convA, HarnessPID: pid, HarnessIsCaller: true}); err != nil {
			t.Fatal(err)
		}
		backdateAgentClaim(t, s, id, time.Minute)
		if tc.body == pair {
			for _, r := range []AgentActivityReport{{Event: ActivityTool, Tool: "REPL"}, {Event: ActivityTool, Tool: "Poll"}, {Event: ActivityToolDone, Tool: "REPL"}} {
				d.recordAgentActivity(s, id, &r, AgentStateWorking)
			}
			backdateAgentClaim(t, s, id, time.Minute)
		}
		if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := s.JoinAgentTranscriptAs(id, "claude-code", "claude-code-jsonl", path, true); err != nil {
			t.Fatal(err)
		}
		s.applyStallHeuristic(time.Now(), time.Second, func(string) int64 { return 0 }, func(pid string) bool {
			return d.scanQuietPane(s, pid, quietTick(time.Now().Add(-time.Second)))
		})
		if row := detectionRow(t, sp, "list-agents", "work", id); row["state"] != tc.want.Name() {
			t.Errorf("got %s, want %s", row["state"], tc.want.Name())
		}
	}
}

func TestStallChecksFreshCodexProgress(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("The test reads open files from procfs.")
	}
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1, AgentStallTimeout: -1})
	s := makeSessionWithWindow(t, d, "demo")
	id := s.GetState().Windows[0].ID
	path := writeTranscript(t, t.TempDir(), convA+".jsonl", "")
	agentInPane(t, d, s, id, "codex", "exec 3<'"+path+"'\nsleep 600\n")
	waitForOpenTranscript(t, s, id, path)
	_, _, _ = s.ApplyAgentReport(id, AgentReport{State: AgentStateWorking, Harness: "codex"})
	backdateAgentClaim(t, s, id, time.Minute)
	now := time.Now()
	body := `{"type":"response_item","timestamp":"` + now.Format(time.RFC3339Nano) + `","payload":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"I will inspect the sample."}]}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.JoinAgentTranscriptAs(id, "codex", "codex-rollout", path, true); err != nil {
		t.Fatal(err)
	}
	w := s.GetState().Windows[0]
	if !d.scanQuietPane(s, w.PTYID, now.Add(-time.Second).UnixNano()) {
		t.Fatal("missed recent work")
	}
	if d.scanQuietPane(s, w.PTYID, now.Add(time.Second).UnixNano()) {
		t.Fatal("old progress kept the turn alive")
	}
}

func TestDeadOwnerCannotConfirmACommand(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1, AgentStallTimeout: -1})
	s := makeSessionWithWindow(t, d, "dead")
	w := s.GetState().Windows[0]
	agentInPane(t, d, s, w.ID, "claude", "sleep 600\n")
	info, ok := d.foregroundResolver(s)(w.PTYID)
	if !ok || info.group == nil {
		t.Skip("no foreground group")
	}
	_, _, _ = s.ApplyAgentReport(w.ID, AgentReport{Harness: "claude-code", State: AgentStateWorking, SessionID: "dead", HarnessPID: info.pid, HarnessIsCaller: true})
	s.stateMu.Lock()
	h := s.agentHarnessPIDs[w.ID]
	h.start--
	s.agentHarnessPIDs[w.ID] = h
	s.stateMu.Unlock()
	d.recordAgentActivity(s, w.ID, &AgentActivityReport{Event: ActivityTool, Tool: "Bash", Target: "sleep 600"}, AgentStateWorking)
	if d.scanQuietPane(s, w.PTYID, time.Now().Add(-time.Second).UnixNano()) {
		t.Fatal("a command outlived its owner")
	}
}

func TestQuietTimersIgnoreFutureWallTime(t *testing.T) {
	for _, silent := range []bool{true, false} {
		s, id := bareSessionWithSilentWindow(t)
		_, _, _ = s.ApplyAgentReport(id, AgentReport{State: AgentStateWorking, Harness: "claude-code"})
		s.stateMu.Lock()
		s.state.Windows[0].AgentStateAt = time.Now().Add(time.Hour).UnixNano()
		s.stateMu.Unlock()
		now := time.Now().Add(time.Minute)
		if silent {
			s.markSilent(now, time.Second)
		} else {
			s.applyStallHeuristic(now, time.Second, func(string) int64 { return 0 }, func(string) bool { return false })
		}
		if w := s.GetState().Windows[0]; w.ShownAgentState() != AgentStateUnknown {
			t.Fatalf("silent=%t: wall time delayed demotion", silent)
		}
	}
}

func TestQuietChecksShareAWakeup(t *testing.T) {
	start := quietTick(time.Now())
	start -= start % int64(time.Second)
	deadline := quietDeadline(start+1, 5*time.Second)
	for i := range 50 {
		at := start + int64(i+1)*int64(10*time.Millisecond)
		if got := quietDeadline(at, 5*time.Second); !got.Equal(deadline) || got.Before(quietTime(at)) {
			t.Fatalf("pane %d scheduled at %s, want %s", i, got, deadline)
		}
	}
}
