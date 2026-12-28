package appui

import (
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestAQuietAgentIsNotDone: the daemon calls an agent without output for 30
// seconds unknown, and counts a finished turn for some of them. The app keeps
// such an agent at work and says since when it is quiet. After an hour it knows
// no state. It is never finished.
func TestAQuietAgentIsNotDone(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixNano() }
	listed := dc.Agent{Session: "web", Window: "w1", Name: "api"}
	with := func(state, reason string, heard time.Duration) dc.Agent {
		ag := listed
		ag.State, ag.Reason, ag.StateAt, ag.LastHeard = state, reason, ago(heard), ago(heard)
		return ag
	}
	var row dc.Agent
	m := NewMobileModel(dc.NewRemote(slowList{on: func(verb string) any {
		switch verb {
		case "hello":
			return map[string]any{"protocol": 1, "version": "test", "instance": "one"}
		case "list-agents":
			return map[string]any{"agents": []dc.Agent{row}}
		}
		return map[string]any{}
	}}, "test"), nil)
	read := func(ag dc.Agent) dc.Agent {
		t.Helper()
		row = ag
		if err := m.Refresh(); err != nil {
			t.Fatal(err)
		}
		return m.State().Agents[0]
	}
	works := with(dc.AgentWorking, "", 10*time.Minute)
	check := func(what string, got dc.Agent, state string, group Group, quiet bool) {
		t.Helper()
		if got.State != state || GroupOf(got, nil) != group || (got.QuietSince != 0) != quiet {
			t.Errorf("%s: state %s, group %v, quiet since %d", what, got.State, GroupOf(got, nil), got.QuietSince)
		}
	}
	for _, reason := range []string{"silent", "no_output"} {
		silent := with(dc.AgentUnknown, reason, 2*time.Minute)
		silent.FinishedUnread = reason == "no_output"
		got := read(silent)
		check("the first list, "+reason, got, dc.AgentWorking, GroupWorking, true)
		if got.QuietSince != silent.LastHeard {
			t.Errorf("quiet since %d, want %d", got.QuietSince, silent.LastHeard)
		}
		read(works)
		if got = read(silent); got.StateAt != works.StateAt {
			t.Errorf("%s: the work began at %d, want %d", reason, got.StateAt, works.StateAt)
		}
		silent.LastHeard = ago(2 * time.Hour)
		check("two hours of "+reason, read(silent), dc.AgentUnknown, GroupQuiet, true)
	}
	check("no state ever", read(with(dc.AgentUnknown, "no_state", time.Minute)), dc.AgentUnknown, GroupQuiet, false)

	read(works)
	say := func(state string) dc.Agent {
		m.Apply(dc.Event{Type: dc.EventAgentState, Session: "web", Window: "w1", State: state})
		return m.State().Agents[0]
	}
	check("an event without output", say(dc.AgentUnknown), dc.AgentWorking, GroupWorking, true)
	check("work again", say(dc.AgentWorking), dc.AgentWorking, GroupWorking, false)
	say(dc.AgentUnknown)
	check("the end of the turn", say(agentDone), agentDone, GroupDone, false)
}
