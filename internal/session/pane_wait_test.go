package session

import (
	"testing"
	"time"
)

func TestWaitAnyShowsCallerAndRestoresReport(t *testing.T) {
	f := newJobFixture(t)
	f.is(AgentStateWorking, AgentSourceProgram)
	cs := &connState{}
	cs.paneBound.Store(&f.window)
	done := make(chan *verbError, 1)
	go func() {
		_, err := f.d.verbWaitFor(cs, []byte(`{"condition":"any","conditions":[{"condition":"agent-message","session":"crew","window":"`+f.window+`"},{"condition":"session-exists","session":"later"}],"timeout":5000}`))
		done <- err
	}()
	waitFor(t, "the pane shows its wait", func() bool { return f.now().ShownWaitsOn() == "for mail or a session" })
	w := f.now()
	if w.ShownAgentState() != AgentStateIdle || w.AgentState != AgentStateWorking || agentReached(&w, map[string]bool{"idle": true}) {
		t.Fatal(w)
	}
	for _, row := range f.sess.windowSummaries() {
		if row.ID == f.window && (row.AgentWaitsOn != w.ShownWaitsOn() || row.AgentState != string(w.ShownAgentState())) {
			t.Errorf("listing shows %q %q", row.AgentState, row.AgentWaitsOn)
		}
	}
	saved, ok := findWindowState(f.sess.handoffRecord().State, f.window)
	if !ok || saved.AgentWaitsOn != "" || saved.AgentState != AgentStateWorking {
		t.Fatalf("a temporary wait survived handoff: %+v", saved)
	}
	stop := f.d.showPaneWait(cs, waitPid)
	if f.now().ShownWaitsOn() != "for a process" {
		t.Fatal("the second wait did not show")
	}
	stop()
	if f.now().ShownWaitsOn() != "for mail or a session" {
		t.Fatal("lost the earlier wait")
	}
	makeSessionWithWindow(t, f.d, "later")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("wait still running")
	}
	if after := f.now(); after.ShownAgentState() != AgentStateWorking || after.ShownWaitsOn() != "" || after.CompletionSeq != w.CompletionSeq {
		t.Fatal(after)
	}
}
