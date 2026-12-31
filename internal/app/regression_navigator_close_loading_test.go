package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestNavigatorWaitsForLinkedPanesBeforeClose(t *testing.T) {
	m := openNavOS(t)
	m.DaemonClient = &session.TUIClient{}
	nav := &m.navigator
	nav.layout = config.NavigatorLayoutTree
	nav.sessions = []navSession{{Host: "build", SessionID: "s1", Name: "jobs", Count: 1}}
	nav.loading = true
	m.NavigatorSelect(0)
	if cmd := m.NavigatorCloseSelected(); cmd != nil || m.ShowSessionClose || m.closeElsewhere != nil {
		t.Fatal("The navigator offered to close the session before it read the panes.")
	}
	m.ApplyNavigatorLoaded(NavigatorLoadedMsg{Gen: nav.gen, Sessions: []navSession{
		{Host: "build", SessionID: "s1", Name: "jobs", Count: 1, Panes: []navPane{{ID: "a", Workspace: 1, AgentState: "working"}}},
	}})
	r, s, ok := m.navigatorTarget()
	if !ok || r.Kind != navRowSession || nav.loading {
		t.Fatal("The navigator did not finish reading the session.")
	}
	if got := m.navigatorClosePlan(r, s).toll; got.Panes != 1 || got.Working != 1 {
		t.Errorf("got counts %+v, want one pane and one working agent", got)
	}
}
