package session

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func adoptNewsSession(t *testing.T, wire handoffSession) *Session {
	t.Helper()
	var rec handoffSession
	roundTripJSON(t, wire, &rec)
	next, err := NewSession("next", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(next.Stop)
	next.adoptState(rec.State, rec)
	return next
}

func TestHandoffWorkingAgentClocks(t *testing.T) {
	const after = 10 * time.Minute
	s, id := bareSessionWithWindow(t)
	newsState(t, s, id, AgentStateWorking, "building")
	backdateAgentClaim(t, s, id, time.Hour)
	start := s.GetState().Windows[0].AgentStateAt
	report := AgentReport{Harness: "claude-code", State: AgentStateIdle, IfState: []AgentState{AgentStateNeedsInput}}
	if _, applied, err := s.ApplyAgentReport(id, report); err != nil || applied || s.agentClaimFor(id).heardAt <= start {
		t.Fatalf("expected a report without a state change, applied = %v, error = %v", applied, err)
	}
	before := s.agentClaimFor(id)
	wire := s.handoffRecord()
	if got := wire.State.Windows[0].AgentStateAt; got != before.heardAt {
		t.Errorf("previous reader sees last activity at %d, want %d", got, before.heardAt)
	}
	if s.GetState().Windows[0].AgentStateAt != start {
		t.Fatal("writing the handoff changed the live state")
	}
	next := adoptNewsSession(t, wire)
	claim := next.agentClaimFor(id)
	if next.GetState().Windows[0].AgentStateAt != start || claim.heardAt != before.heardAt {
		t.Error("the upgrade confused the state change with the last report")
	}
	if time.Duration(claim.turnAt-before.turnAt).Abs() > time.Second || time.Duration(claim.quietAt-before.quietAt).Abs() > time.Second {
		t.Error("the upgrade reset the turn or the silence timer")
	}

	wire.Agents[id] = handoffAgent{Source: AgentSourceReport}
	wire.State.Windows[0].AgentStateAt = start
	next = adoptNewsSession(t, wire)
	downgrade := next.handoffRecord()
	clocks := downgrade.Agents[id].Working
	if clocks == nil || clocks.StateAt != start || clocks.HeardAt != 0 || clocks.WorkAt != 0 {
		t.Fatalf("the grace interval changed the worker's timestamps: %+v", clocks)
	}
	var previous struct {
		State *SessionState `json:"state"`
	}
	roundTripJSON(t, downgrade, &previous)
	if got := previous.State.Windows[0].AgentStateAt; got != clocks.QuietAt {
		t.Errorf("previous reader counts silence from %d, want the start of grace at %d", got, clocks.QuietAt)
	}
	now := time.Now()
	if next.markSilent(now.Add(after-time.Second), after) != 0 {
		t.Fatal("the upgrade marked a worker silent after a recent report")
	}
	if w := next.GetState().Windows[0]; w.AgentStateAt != start || w.AgentState != AgentStateWorking {
		t.Fatal("the upgrade restarted the worker's turn")
	}
	if next.markSilent(now.Add(after), after) != 1 {
		t.Fatal("the worker did not go silent after a full interval without a report")
	}
	newsState(t, next, id, AgentStateWorking, "testing")
	if w := next.GetState().Windows[0]; w.AgentReason != "" || w.ShownAgentState() != AgentStateWorking {
		t.Fatal("a new report did not clear the warning")
	}
}

func TestHandoffKeepsWorkDeadline(t *testing.T) {
	s, id := bareSessionWithWindow(t)
	newsState(t, s, id, AgentStateWorking, "building")
	backdateAgentClaim(t, s, id, time.Hour)
	now := time.Now()
	s.confirmWork(id, "claude-code", quietTick(now.Add(-3*time.Minute)))
	work := s.agentClaimFor(id).workAt
	wire := s.handoffRecord()
	if work == 0 || wire.State.Windows[0].AgentStateAt != work {
		t.Fatal("the previous reader missed recent work")
	}
	next := adoptNewsSession(t, wire)
	if next.agentClaimFor(id).workAt != work || next.markSilent(now.Add(6*time.Minute), 10*time.Minute) != 0 {
		t.Fatal("the upgrade lost recent work")
	}
	if next.markSilent(now.Add(8*time.Minute), 10*time.Minute) != 1 {
		t.Fatal("the upgrade postponed the warning")
	}
	again := adoptNewsSession(t, next.handoffRecord())
	if again.GetState().Windows[0].AgentReason != AgentReasonSilent {
		t.Fatal("the upgrade cleared an existing warning")
	}
}

func pendingHandoffNews(t *testing.T, d *Daemon, remote bool) (*Session, string) {
	t.Helper()
	d.SetAgentNews("root")
	s, root, parent := twoWindowSession(t, d, "crew")
	for _, r := range []AgentReport{
		{State: AgentStateNeedsInput, Kind: "question", Message: "Which file?"},
		{State: AgentStateNeedsInput, Kind: "approval", Message: "Approve?"},
		{State: AgentStateErrored, Message: "build failed"},
		{State: AgentStateLimitReached, Message: "resets 9am"},
	} {
		w, err := s.AddDaemonWindow(r.State.Name(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if remote {
			if err := s.mutateState(func(st *SessionState) error {
				i, err := findWindowStateIndex(st.Windows, w.ID)
				if err != nil {
					return err
				}
				st.Windows[i].LinkLead = &LinkLead{Machine: "home", Session: "leads", Window: root}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		} else {
			s.setAgentParent(w.ID, &agentParent{ref: PaneRef{Session: s.Name(), Window: parent}, link: AgentLink{
				Root: PaneRef{Session: s.Name(), Window: root}, Depth: 2,
			}})
		}
		newsState(t, s, w.ID, AgentStateWorking, "")
		r.Harness = "claude-code"
		if _, applied, err := s.ApplyAgentReport(w.ID, r); err != nil || !applied {
			t.Fatalf("cannot set %s: %v", r.State, err)
		}
	}
	if len(d.ends.waiting()) == 0 {
		t.Fatal("no urgent news waits for the handoff")
	}
	d.flushAgentEnds()
	return s, root
}

func checkUrgentNews(t *testing.T, text string) {
	t.Helper()
	for _, want := range []string{"Which file?", "waits on an approval", "build failed", "9am"} {
		if strings.Count(text, want) != 1 {
			t.Errorf("expected one %q in %s", want, text)
		}
	}
}

func TestHandoffV5AgentNewsIsOptional(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s, root := pendingHandoffNews(t, d, false)
	record := handoffDaemon{Mail: d.agents.handoffState(), Attention: json.RawMessage(`{"items":[]}`)}
	d.handoffWindowRecords(&record)
	if len(record.AgentNews.Reports) == 0 || len(record.AgentNews.Deferred) != 0 {
		t.Fatalf("unexpected state after the flush: %+v", record.AgentNews)
	}
	type previousDaemon struct {
		Attention json.RawMessage `json:"attention"`
		Mail      handoffMail     `json:"mail"`
	}
	var old previousDaemon
	roundTripJSON(t, record, &old)
	bus := newAgentBus()
	bus.restore(old.Mail, nil)
	var text strings.Builder
	for _, m := range bus.unreadFor(s.ID, root) {
		text.WriteString(m.Text)
	}
	checkUrgentNews(t, text.String())

	var current handoffDaemon
	roundTripJSON(t, old, &current)
	if !reflect.DeepEqual(current.Mail, record.Mail) || !reflect.DeepEqual(current.Attention, record.Attention) {
		t.Fatal("the handoff changed the mailbox or the Inbox")
	}
	var next Daemon
	next.restoreWindowRecords(current)
	next.resumeFinishes()
	if !reflect.DeepEqual(next.ends.handoffNews(), handoffNews{}) || len(next.ends.waiting()) != 0 {
		t.Fatal("missing news created pending notices or worker receipts")
	}
}

func TestHandoffV5UrgentNewsInOutbox(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	if !d.outbox.pause() {
		t.Fatal("cannot pause the outbox")
	}
	_, root := pendingHandoffNews(t, d, true)
	data, err := os.ReadFile(d.outbox.path)
	if err != nil {
		t.Fatal(err)
	}
	var old struct {
		Entries []struct {
			To     string                 `json:"to"`
			Params sendAgentMessageParams `json:"params"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(data, &old); err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, e := range old.Entries {
		if e.To == root {
			text.WriteString(e.Params.Text)
		}
	}
	checkUrgentNews(t, text.String())
}

func TestUpgradeKeepsTurnAcrossQuestion(t *testing.T) {
	s, id := bareSessionWithWindow(t)
	report(t, s, id, AgentStateWorking)
	backdateTurn(t, s, id, agentMinTurn+time.Second)
	report(t, s, id, AgentStateNeedsInput)
	next := adoptNewsSession(t, s.handoffRecord())
	report(t, next, id, AgentStateWorking)
	report(t, next, id, AgentStateIdle)
	if n := completionSeqOf(t, next, id); n != 1 {
		t.Fatalf("The agent finished one turn. Got %d", n)
	}
}
