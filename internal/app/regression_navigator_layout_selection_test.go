package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestNavigatorLayoutKeepsTheSelectedBranch(t *testing.T) {
	m := openNavOS(t)
	nav := &m.navigator
	nav.layout = config.NavigatorLayoutTree
	nav.sessions = []navSession{
		{Name: "home", Current: true, Panes: []navPane{{ID: "a", Workspace: 1, Focused: true}}},
		{Name: "work", Panes: []navPane{{ID: "b", Workspace: 1, Focused: true}, {ID: "c", Workspace: 2}}},
	}
	work := &nav.sessions[1]
	m.navigatorSelectKey(work.key())
	m.NavigatorCycleLayout()
	check := func(want string) {
		t.Helper()
		r, s, ok := m.navigatorTarget()
		if !ok || r.Kind != navRowPane || s.Name != "work" || s.Panes[r.Pane].ID != want {
			t.Fatalf("got row %+v in %s, want pane %s in work", r, nav.layout, want)
		}
	}
	check("b")
	navCursorOnPane(t, m, "c")
	m.NavigatorCycleLayout()
	check("c")
	ws := m.navRowKey(navRow{Kind: navRowWorkspace, Session: 1, Workspace: 2})
	nav.expanded[ws] = false
	m.NavigatorCycleLayout()
	check("c")
	m.navigatorSelectKey(ws)
	m.NavigatorCycleLayout()
	check("c")
}
