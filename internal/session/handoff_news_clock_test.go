package session

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func adoptClockWorker(t *testing.T, s *Session, m *handoffManifest) (*Daemon, *Session) {
	t.Helper()
	var wire handoffManifest
	roundTripJSON(t, m.Sessions, &wire.Sessions)
	roundTripJSON(t, m.Daemon.AgentNews, &wire.Daemon.AgentNews)
	next, worker := freshNewsWorker(t, s, &wire)
	next.events = newEventHub()
	next.openMailbox(worker)
	return next, worker
}

func TestHandoffRepeatedFinish(t *testing.T) {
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
	newsState(t, s, id, AgentStateDone, "early")
	d.flushAgentEnds()
	m := newsManifest(t, d, s)
	m.Sessions[0].Transcripts = nil
	for _, state := range []AgentState{AgentStateDone, AgentStateIdle} {
		t.Run(state.Name(), func(t *testing.T) {
			next, worker := adoptClockWorker(t, s, m)
			b, _ := next.ends.take(l.key(), 0)
			if b == nil || len(b.news) != 1 || b.news[0].held == nil {
				t.Fatal("Expected one resumed finish with an open turn.")
			}
			n := b.news[0]
			if line, _, _, ok := next.newsLineOf(l, n); ok || !line.open {
				t.Fatal("The resumed finish lost its hold.")
			}
			before, _ := findWindowState(worker.GetState(), id)
			_, applied, err := worker.ApplyAgentReport(id, AgentReport{Harness: "claude-code", State: state, Message: "early"})
			after, _ := findWindowState(worker.GetState(), id)
			if err != nil || !applied || after.AgentState != state || after.AgentStateAt <= before.AgentStateAt ||
				after.CompletionSeq != before.CompletionSeq || after.AgentMessage != before.AgentMessage {
				t.Fatalf("Expected a fresh report for the same result. Got error %v.", err)
			}
			if line, _, _, ok := next.newsLineOf(l, n); ok || !line.open {
				t.Error("A repeated result released the held finish.")
			}
			stale := *n.held
			stale.Owner.Start++
			if _, open := next.turnEvidence(worker, after, &stale); open {
				t.Fatal("The hold survived a change of owner.")
			}
			next.ends.add(l, time.Now(), nil, n)
			next.flushAgentEnds()
			if len(next.agents.unreadFor(worker.ID, lead)) != 0 {
				t.Fatal("The lead received the early result.")
			}
			second := handoffManifest{Sessions: []handoffSession{next.sessionWithWork(worker)}}
			next.handoffWindowRecords(&second.Daemon)
			saved := second.Daemon.AgentNews
			if len(saved.Deferred) != 1 || saved.Deferred[0].Open == nil || saved.Deferred[0].Open.StateAt != after.AgentStateAt {
				t.Fatal("The next handoff lost the repeated result.")
			}
			if data, err := json.Marshal(saved); err != nil || strings.Contains(string(data), "early") || strings.Contains(string(data), "private") {
				t.Fatal("The hold retained report or transcript text.")
			}
			last, child := adoptClockWorker(t, worker, &second)
			if state == AgentStateIdle {
				batch, _ := last.ends.take(l.key(), 0)
				if batch == nil || len(batch.news) != 1 {
					t.Fatal("the finish did not survive the second handoff")
				}
				newsState(t, child, id, AgentStateDone, "early")
				last.ends.add(l, time.Now(), nil, childNews{session: child.Name(), window: id, at: time.Now().UnixNano(), finished: true})
				last.ends.add(l, time.Now(), nil, batch.news[0])
			}
			last.flushAgentEnds()
			if len(last.agents.unreadFor(child.ID, lead)) != 0 || len(last.ends.handoffNews().Deferred) != 1 {
				t.Fatal("The second worker released the same result.")
			}
			last.resumeFinishes()
			newsState(t, child, id, AgentStateDone, "Checked.")
			last.flushAgentEnds()
			mail := last.agents.unreadFor(child.ID, lead)
			if len(mail) != 1 || !strings.Contains(mail[0].Text, "Checked.") || strings.Contains(mail[0].Text, "early") {
				t.Fatal("The lead did not receive exactly one final answer.")
			}
			newsState(t, worker, id, AgentStateWorking, "")
			newsState(t, worker, id, AgentStateIdle, "early")
			if line, _, _, ok := next.newsLineOf(l, n); !ok || line.open {
				t.Fatal("The old hold survived a new turn.")
			}
		})
	}
}

func TestHandoffCommandTurnover(t *testing.T) {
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
		t.Fatalf("Cannot start the turn. Got error %v.", err)
	}
	backdateAgentClaim(t, s, w.ID, 36*time.Minute)
	d.activity.add(s.ID, s.Name(), w.ID, AgentActivityEntry{Kind: ActivityTool, Tool: "Bash", Target: "sleep 600"}, true)
	m := newsManifest(t, d, s)
	for _, kind := range []string{ActivityToolFailed, ActivityToolDone, ActivitySaid} {
		t.Run(kind, func(t *testing.T) {
			next, worker := adoptClockWorker(t, s, m)
			cur := worker.GetState().Windows[0]
			if next.runningTool(worker, cur) == nil {
				t.Fatal("The command did not survive handoff.")
			}
			want := kind == ActivitySaid
			if !want {
				success := kind == ActivityToolDone
				next.activity.add(worker.ID, worker.Name(), w.ID, AgentActivityEntry{Kind: kind, Tool: "Bash", Target: "sleep 600", OK: &success}, true)
			}
			firstCheck := activityRingSize - 1
			if kind == ActivityToolDone {
				firstCheck = activityRingSize
			}
			for i := 1; i <= activityRingSize; i++ {
				next.activity.add(worker.ID, worker.Name(), w.ID, AgentActivityEntry{Kind: ActivitySaid, Text: "private progress"}, true)
				if i < firstCheck {
					continue
				}
				worker.stateMu.RLock()
				owner, claim := worker.agentHarnessPIDs[w.ID], worker.agentClaims[w.ID]
				worker.stateMu.RUnlock()
				if got := next.runningTool(worker, cur); (got != nil) != want {
					t.Errorf("Incorrect command display after %d messages.", i)
				}
				if at, cmd := next.workEvidence(worker, cur, owner, claim, 0); (cmd != nil) != want || (at != 0) != want {
					t.Errorf("Incorrect silence evidence after %d messages.", i)
				}
				rec := next.sessionWithWork(worker)
				if clocks := rec.Agents[w.ID].Working; clocks == nil || (clocks.Command != nil) != want {
					t.Errorf("Incorrect command in the next handoff after %d messages.", i)
				}
				if data, err := json.Marshal(rec.Agents); err != nil || strings.Contains(string(data), "private progress") {
					t.Fatal("The next handoff retained activity text.")
				}
			}
		})
	}
}
