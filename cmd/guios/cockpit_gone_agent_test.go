package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

// TestAgentsViewOutlivesAnEndedSession is a crash regression test.
// With the agents view open on an agent, its session was
// ended from the CLI. The new agent list came in with no agents; before
// the next frame built the rows again, an agent-state event read the
// selected row's agent index into the empty list, and guios stopped:
// "index out of range [1] with length 0" in ckSelectedAgent.
//
// How this could pass wrongly: with the rows thrown away, nothing would
// panic but a list that only lost one agent would lose the selection too.
// The second case keeps the selected agent at its new index.
func TestAgentsViewOutlivesAnEndedSession(t *testing.T) {
	api := client.Agent{Session: "agents", Window: "w1", Name: "api-server"}
	review := client.Agent{Session: "agents", Window: "w2", Name: "review"}
	a := &App{}
	ck := &a.ck
	ck.setAgents([]client.Agent{api, review})
	ck.rows = []ckRow{{kind: ckRowHead, agent: -1, key: "h"}, {agent: 0, key: "a"}, {agent: 1, key: "r"}}
	ck.sel = "r"

	ck.setAgents([]client.Agent{review})
	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("ASSERTION: the agents view panicked when a session ended: %v", p)
		}
	}()
	if ag, ok := a.ckSelectedAgent(); !ok || ag.Name != "review" {
		t.Fatalf("ASSERTION: after api-server ended, the selected agent is %+v (%v), want review", ag, ok)
	}

	ck.setAgents(nil)
	if ag, ok := a.ckSelectedAgent(); ok {
		t.Fatalf("ASSERTION: with no agents, the view still selects %+v", ag)
	}
}
