package session

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func newsManifest(t *testing.T, d *Daemon, s *Session) *handoffManifest {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "handoff")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := handoffRun{d: d, file: f, prev: &prevBinary{}}
	if err := r.writeManifest([]*Session{s}, nil); err != nil {
		t.Fatal(err)
	}
	m, err := readHandoffManifest(f)
	if err != nil {
		t.Fatal(err)
	}
	if m.Header.Version != 5 || len(m.Sessions) != 1 {
		t.Fatal("Expected one version 5 session.")
	}
	return m
}

func freshNewsWorker(t *testing.T, old *Session, m *handoffManifest) (*Daemon, *Session) {
	t.Helper()
	next := &Daemon{
		ctx: t.Context(), manager: NewManager(), agentMatcher: newAgentMatcher(nil),
		activity: newActivityStore(nil), agents: newAgentBus(),
	}
	next.SetAgentNews("root")
	next.ends.tell = next.tellLead
	next.restoreWindowRecords(m.Daemon)
	rec := m.Sessions[0]
	s, err := NewSession(rec.State.Name, &SessionConfig{restoreID: rec.ID}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	s.ptysMu.Lock()
	for _, w := range rec.State.Windows {
		if p := old.GetPTY(w.PTYID); p != nil {
			s.ptys[w.PTYID] = p
		}
	}
	s.ptysMu.Unlock()
	s.adoptState(rec.State, rec)
	next.manager.sessions[s.Name()] = s
	next.manager.byID[s.ID] = s
	t.Cleanup(func() {
		for _, lead := range next.ends.waiting() {
			next.ends.take(lead.key(), 0)
		}
		s.ptysMu.Lock()
		clear(s.ptys)
		s.ptysMu.Unlock()
		s.Stop()
	})
	next.resumeFinishes()
	return next, s
}

// TestHandoffOpenTurn checks that an open turn holds its finish across an
// upgrade, with the transcript in the manifest and from a daemon that wrote
// none.
func TestHandoffOpenTurn(t *testing.T) {
	for _, tc := range []struct {
		state   AgentState
		carried bool
	}{{AgentStateIdle, false}, {AgentStateDone, false}, {AgentStateIdle, true}, {AgentStateDone, true}} {
		state := tc.state
		t.Run(fmt.Sprintf("%s/carried=%v", state.Name(), tc.carried), func(t *testing.T) {
			d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1, AgentStallTimeout: -1})
			s, lead, id := twoWindowSession(t, d, "crew")
			l := newsLead{ref: PaneRef{Session: s.Name(), Window: lead}}
			s.setAgentParent(id, &agentParent{ref: l.ref, link: AgentLink{Root: l.ref, Depth: 1}})
			agentInPane(t, d, s, id, "claude", "sleep 600\n")
			newsState(t, s, id, AgentStateWorking, "")
			body := ccRecord(t, "first", "private question", "") + recLine(t, map[string]any{
				"type": "assistant", "timestamp": "2026-12-23T10:00:01Z",
				"message": map[string]any{
					"id": "m1", "stop_reason": "tool_use",
					"content": []any{map[string]any{"type": "text", "text": "private step"}},
				},
			})
			joinRecord(t, s, id, "claude-code", "claude-code-jsonl", convA, body)
			newsState(t, s, id, state, "early")
			before, _ := findWindowState(s.GetState(), id)
			if !d.turnOpen(s, before) {
				t.Fatal("The worker has no verified open turn.")
			}
			d.flushAgentEnds()
			m := newsManifest(t, d, s)
			if len(m.Daemon.AgentNews.Deferred) != 1 {
				t.Fatal("The open turn did not defer its finish.")
			}
			data, err := json.Marshal(m.Daemon.AgentNews)
			if err != nil || strings.Contains(string(data), "private") || strings.Contains(string(data), ".jsonl") {
				t.Fatal("The notice retained transcript data.")
			}
			if !tc.carried {
				m.Sessions[0].Transcripts = nil
			}
			next, worker := freshNewsWorker(t, s, m)
			b, _ := next.ends.take(l.key(), 0)
			if b == nil || len(b.news) != 1 {
				t.Fatal("The new daemon did not resume one finish.")
			}
			n := b.news[0]
			if _, ok := worker.joinedConversation(id); ok != tc.carried || next.turnOpen(worker, before) != tc.carried {
				t.Fatalf("The new worker has a transcript: %v. Want %v.", ok, tc.carried)
			}
			if line, _, _, ok := next.newsLineOf(l, n); ok || !line.open {
				t.Fatal("The new daemon announced the open tool step.")
			}
			if len(next.ends.waiting()) != 0 {
				t.Fatal("The handoff resumed the finish twice.")
			}
			if state == AgentStateIdle {
				newsState(t, worker, id, AgentStateErrored, "real failure")
				if line, _, _, ok := next.newsLineOf(l, n); !ok || line.open || !strings.Contains(line.text, "real failure") {
					t.Fatal("The held idle notice hid a failure.")
				}
				return
			}
			joinRecord(t, worker, id, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "first", "private question", "Checked."))
			if line, _, _, ok := next.newsLineOf(l, n); !ok || line.open {
				t.Fatal("A verified closed transcript did not release the held turn.")
			}
			newsState(t, worker, id, AgentStateDone, "Checked.")
			if line, _, _, ok := next.newsLineOf(l, n); !ok || !line.finished || !strings.Contains(line.text, "Checked.") {
				t.Fatal("The final answer did not release the finish.")
			}
		})
	}
}

func TestHandoffRunningCommand(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1, AgentStallTimeout: -1, AgentSilentAfter: -1})
	s := makeSessionWithWindow(t, d, "crew")
	w := s.GetState().Windows[0]
	agentInPane(t, d, s, w.ID, "claude", "sleep 600\n")
	info, ok := d.foregroundResolver(s)(w.PTYID)
	if !ok || info.group == nil || !readHarnessProc(info.pid).timed {
		t.Skip("The platform has no timed foreground group.")
	}
	eventually(t, "the command is running", 5*time.Second, func() bool {
		current, ok := d.foregroundResolver(s)(w.PTYID)
		return ok && commandInGroup(current, "sleep 600", info.pid)
	})
	_, applied, err := s.ApplyAgentReport(w.ID, AgentReport{State: AgentStateWorking, Harness: "claude-code", SessionID: "outer", HarnessPID: info.pid, HarnessIsCaller: true})
	if err != nil || !applied {
		t.Fatalf("Cannot start the turn: %v", err)
	}
	backdateAgentClaim(t, s, w.ID, 36*time.Minute)
	now := time.Now()
	start := now.Add(-35*time.Minute - 5*time.Second)
	add := func(kind string, at time.Time) {
		yes := true
		d.activity.add(s.ID, s.Name(), w.ID, AgentActivityEntry{Kind: kind, Tool: "Bash", Target: "sleep 600", Text: "private context", At: at.UnixNano(), recorded: quietTick(at), OK: &yes}, true)
	}
	add(ActivityTool, start.Add(-30*time.Minute))
	add(ActivityToolDone, start.Add(-10*time.Minute))
	add(ActivityTool, start)
	m := newsManifest(t, d, s)
	if data, err := json.Marshal(m.Sessions[0].Agents); err != nil || strings.Contains(string(data), "private context") {
		t.Fatal("The handoff copied activity text.")
	}
	next, worker := freshNewsWorker(t, s, m)
	next.silent.ns.Store(int64(10 * time.Minute))
	next.clock = &waitClock{now: func() time.Time { return now }}
	if next.activity.has(worker.ID, w.ID) {
		t.Fatal("The new daemon replayed the activity log.")
	}
	next.checkSilent(worker, now, 10*time.Minute)
	cur := worker.GetState().Windows[0]
	cmd := next.runningTool(worker, cur)
	if cur.AgentReason != "" || cmd == nil || cmd.description(now) != "runs sleep 600 for 35 minutes" {
		t.Fatal("The upgrade lost the command or its deadline.")
	}
	worker.stateMu.Lock()
	claim := worker.agentClaims[w.ID]
	old := claim.command
	if old == nil {
		worker.stateMu.Unlock()
		t.Fatal("The silence check lost the command.")
	}
	stale := *old
	stale.owner.start++
	claim.command = &stale
	worker.setAgentClaim(w.ID, claim)
	worker.stateMu.Unlock()
	if next.runningTool(worker, cur) != nil {
		t.Fatal("The worker accepted a different process start.")
	}
	worker.stateMu.Lock()
	claim.command = old
	worker.setAgentClaim(w.ID, claim)
	worker.stateMu.Unlock()
	now = start.Add(61 * time.Minute)
	next.checkSilent(worker, now, 10*time.Minute)
	cur = worker.GetState().Windows[0]
	if cur.AgentReason != AgentReasonSilent || next.runningTool(worker, cur) == nil {
		t.Fatal("The overdue command did not become silent.")
	}
	next.activity.add(worker.ID, worker.Name(), w.ID, AgentActivityEntry{Kind: ActivityToolFailed, Tool: "Bash", Target: "sleep 600"}, true)
	if next.runningTool(worker, cur) != nil {
		t.Fatal("A failed tool still appears to run.")
	}
}
