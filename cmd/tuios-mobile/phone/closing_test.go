package phone_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func quietPanes(b *phonetest.Backend) {
	for i := range b.Machines[0].State.Agents {
		ag := &b.Machines[0].State.Agents[i]
		if ag.Session == "web" && ag.Window == "w1" {
			ag.State, ag.StateAt = dc.AgentIdle, 100
		}
	}
	b.Machines[0].State.Items = nil
	b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "auth-refresh", Harness: "claude-code", Agent: dc.AgentIdle, AgentAt: 100}, {ID: "p3", DisplayName: "shell", Foreground: "-zsh"}}
}

func expectOf(t *testing.T, p map[string]any) dc.Expect {
	t.Helper()
	x, ok := p["expect"].(dc.Expect)
	if !ok {
		t.Fatalf("the machine gets no condition: %v", p)
	}
	return x
}

// TestCloseSeesNewWork: the agent rests in the list of the app, and the machine
// just now says that it works or asks. The app asks before it closes the pane.
func TestCloseSeesNewWork(t *testing.T) {
	for state, words := range map[string]string{
		dc.AgentWorking:    "auth-refresh still works here. Close it?",
		dc.AgentNeedsInput: "auth-refresh waits for your answer. Close it?",
	} {
		t.Run(state, func(t *testing.T) {
			var closed asked
			r := terminal(t, aTablet, func(b *phonetest.Backend) { quietPanes(b); closed = ask(b, "close-window", nil) })
			r.b.Change(func() { r.b.Panes[0].Agent, r.b.Panes[0].AgentAt = state, 200 })
			r.tap("Close auth-refresh")
			r.until("no question", func() bool { return r.HasText(words) })
			r.tap("Cancel")
			closed.none(t)
			if !r.onScreen("Terminal auth-refresh") {
				t.Fatal("the pane went before the answer")
			}
			r.tap("Close auth-refresh")
			r.until("no question", func() bool { return r.HasText(words) })
			r.tap("Close pane")
			if x := expectOf(t, closed.next(r)); x.Harness != "claude-code" || x.AtRest || x.NoQuestion != (state == dc.AgentWorking) {
				t.Errorf("the machine compares %+v", x)
			}
		})
	}
}

// TestCloseAsksAgainForOtherWork: the person agrees to end the work of an agent,
// and by then the agent asks something. That is another question.
func TestCloseAsksAgainForOtherWork(t *testing.T) {
	var closed asked
	r := terminal(t, aTablet, func(b *phonetest.Backend) {
		quietPanes(b)
		b.Panes[0].Agent, b.Panes[0].AgentAt = dc.AgentWorking, 200
		closed = ask(b, "close-window", nil)
	})
	r.tap("Close auth-refresh")
	r.until("no question", func() bool { return r.HasText("auth-refresh still works here. Close it?") })
	r.b.Change(func() { r.b.Panes[0].Agent, r.b.Panes[0].AgentAt = dc.AgentNeedsInput, 300 })
	r.tap("Close pane")
	r.until("no second question", func() bool { return r.HasText("auth-refresh waits for your answer. Close it?") })
	closed.none(t)
}

// TestCloseIsForAPaneAtRest: work starts between the look of the app and the
// close. The machine refuses, the pane comes back and the app asks.
func TestCloseIsForAPaneAtRest(t *testing.T) {
	var tries atomic.Int32
	r := terminal(t, aTablet, func(b *phonetest.Backend) {
		quietPanes(b)
		if b.On == nil {
			b.On = map[string]func(string, map[string]any) (any, error){}
		}
		b.On["close-window"] = func(_ string, p map[string]any) (any, error) {
			if x := p["expect"].(dc.Expect); x.AtRest && tries.Add(1) > 0 {
				return nil, &dc.VerbCallError{Code: dc.ErrVerbConditionFailed, Message: "no", Hint: &dc.VerbHint{Param: "expect.at_rest"}}
			}
			return map[string]any{}, nil
		}
	})
	r.tap("Close auth-refresh")
	r.until("no question", func() bool { return r.HasText("auth-refresh changed just now. Close it?") })
	r.tap("Cancel")
	if tries.Load() != 1 || !r.onScreen("Terminal auth-refresh") {
		t.Fatalf("the pane is gone after %d tries: %q", tries.Load(), r.Texts())
	}
	r.tap("Close auth-refresh")
	r.until("no question", func() bool { return r.HasText("auth-refresh changed just now. Close it?") })
	r.tap("Close pane")
	r.until("the pane closes", func() bool { return strings.Contains(strings.Join(r.Texts(), "\n"), "Closed auth-refresh.") })
}
