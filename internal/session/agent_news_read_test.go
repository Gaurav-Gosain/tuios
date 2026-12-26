package session

import (
	"strings"
	"testing"
)

func TestNewsReadOlderAnswer(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s := makeSessionWithWindow(t, d, "crew")
	id := s.GetState().Windows[0].ID
	if err := s.mutateState(func(st *SessionState) error {
		st.Windows[0].LinkLead = &LinkLead{Machine: "home", Session: "leads", Window: "lead"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	agentInPane(t, d, s, id, "claude", "sleep 600\n")
	newsState(t, s, id, AgentStateWorking, "")
	joinRecord(t, s, id, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "q", "Check this", "earlier answer"))
	newsState(t, s, id, AgentStateErrored, "current failure")
	d.flushAgentEnds()
	d.outbox.mu.Lock()
	entries := append([]outboxEntry(nil), d.outbox.entries...)
	d.outbox.mu.Unlock()
	if len(entries) != 1 || !strings.Contains(newsPreview(d, entries[0]), "current failure") {
		t.Fatal("The outbox needs a current failure.")
	}
	c := &connState{viaLink: true, linkPeer: "home"}
	v, err := d.verbReadAgent(c, mustJSON(map[string]string{"session": s.Name(), "window": id}))
	if err != nil {
		t.Fatal(err)
	}
	got := v.(*ReadAgentResult)
	if len(got.Turns) != 1 || got.Turns[0].Answer != "earlier answer" || got.Open != nil {
		t.Fatalf("Expected the earlier answer. Got %+v", got)
	}
	if body := newsPreview(d, entries[0]); !strings.Contains(body, "current failure") {
		t.Fatalf("Reading the earlier answer hid the failure. Got %s", body)
	}
}

func TestNewsReadEndsDuringANewFailure(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s, lead, worker := twoWindowSession(t, d, "crew")
	c := &connState{}
	c.paneBound.Store(&lead)
	newsState(t, s, worker, AgentStateWorking, "")
	newsState(t, s, worker, AgentStateDone, "old")
	prev, _ := findWindowState(s.GetState(), worker)
	newsState(t, s, worker, AgentStateWorking, "")
	newsState(t, s, worker, AgentStateErrored, "failed")
	now, _ := findWindowState(s.GetState(), worker)
	d.noteReadFinish(c, worker, prev.AgentStateAt)
	reader := d.newsReader(c)
	if !d.ends.wasTold(reader, worker, prev.AgentStateAt) || d.ends.wasTold(reader, worker, now.AgentStateAt) {
		t.Fatal("The read covered the wrong state.")
	}
}
