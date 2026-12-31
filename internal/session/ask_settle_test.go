package session

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestAskWaitsThroughAShortRestAndASilentTurn(t *testing.T) {
	f := newGateFixture(t, 1)
	id := f.panes[0]
	report := func(state AgentState) {
		t.Helper()
		if _, _, err := f.sess.ApplyAgentReport(id, AgentReport{State: state, Harness: "claude-code"}); err != nil {
			t.Fatal(err)
		}
	}
	results := f.startAsks(t, 100*time.Millisecond)
	pollUntil(t, 5*time.Second, "the ask subscribes", func() bool { return len(f.subs()) >= 2 })
	for _, state := range []AgentState{AgentStateWorking, AgentStateDone, AgentStateIdle, AgentStateWorking} {
		report(state)
	}
	select {
	case r := <-results:
		t.Fatalf("the ask ended with %q on %q while the agent works", r.settledBy, r.state)
	case <-time.After(4 * askRestHold):
	}
	report(AgentStateDone)
	select {
	case r := <-results:
		if r.settledBy != "agent-state" || r.state != AgentStateDone.Name() {
			t.Fatalf("the ask ended with %q on %q, want agent-state on done", r.settledBy, r.state)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the ask did not end after the turn")
	}
}

func TestAskEndsOnTheStateWhoseEventIsLate(t *testing.T) {
	for _, state := range []AgentState{AgentStateDone, AgentStateNeedsInput} {
		t.Run(state.Name(), func(t *testing.T) {
			f := newGateFixture(t, 1)
			id := f.panes[0]
			results := f.startAsks(t, 100*time.Millisecond)
			pollUntil(t, 5*time.Second, "the ask subscribes", func() bool { return len(f.subs()) >= 2 })
			f.sess.stateMu.Lock()
			for i := range f.sess.state.Windows {
				if w := &f.sess.state.Windows[i]; w.ID == id {
					w.AgentState, w.AgentStateAt = state, time.Now().UnixNano()
				}
			}
			f.sess.stateMu.Unlock()
			select {
			case r := <-results:
				if r.settledBy != "agent-state" || r.state != state.Name() {
					t.Fatalf("the ask ended with %q on %q, want agent-state on %s", r.settledBy, r.state, state.Name())
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the ask did not end")
			}
		})
	}
}

func TestAskDoesNotTakeTheAnswerBeforeItsQuestion(t *testing.T) {
	entry := func(id, role, text string) transcriptview.Entry {
		return transcriptview.Entry{ID: id, Role: role, Kind: transcriptview.KindText, Text: text}
	}
	page := transcriptview.Page{Reset: true, Entries: []transcriptview.Entry{
		entry("q1", transcriptview.RoleUser, "first"), entry("a1", transcriptview.RoleAssistant, "old answer"),
	}}
	mark := askMark{joined: true, cursor: "oc1", last: "a1"}
	if text, ok := replyAfter(page, mark, time.Now(), "second"); ok {
		t.Fatalf("the ask returned %q before the question was in the conversation", text)
	}
	page.Entries = append(page.Entries, entry("q2", transcriptview.RoleUser, "second"), entry("a2", transcriptview.RoleAssistant, "new answer"))
	if text, ok := replyAfter(page, mark, time.Now(), "second"); !ok || text != "new answer" {
		t.Fatalf("the ask returned %q, %t, want the new answer", text, ok)
	}
}
