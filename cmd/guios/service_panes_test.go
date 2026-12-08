package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// TestServiceStatusCountsEveryPane: Settings, Advanced read "6 sessions, 6
// panes" while 17 panes were open. It added up each
// session's Panes, which hold only the panes of the workspace the session
// shows. The count must take every workspace and the minimized panes.
//
// How this could pass wrongly: a count of Workspaces alone would miss a
// session from a client that sends no workspace list; the second session
// has none.
func TestServiceStatusCountsEveryPane(t *testing.T) {
	st := proto.State{Sessions: []proto.Session{
		{
			ID:         "s1",
			Panes:      []proto.Pane{{ID: "p1"}, {ID: "p2"}},
			Others:     []proto.Pane{{ID: "p3", Workspace: 2}, {ID: "p4", Workspace: 2}, {ID: "p5", Workspace: 3}},
			Minimized:  []proto.Pane{{ID: "p6"}},
			Workspace:  1,
			Workspaces: []proto.Workspace{{N: 1, Panes: 3, Minimized: 1}, {N: 2, Panes: 2}, {N: 3, Panes: 2, Minimized: 1}},
		},
		{ID: "s2", Panes: []proto.Pane{{ID: "q1"}}, Others: []proto.Pane{{ID: "q2", Workspace: 4}}},
	}}
	if got, want := paneTotal(&st), 7+2; got != want {
		t.Fatalf("ASSERTION: the status counts %d panes, want %d", got, want)
	}
}
