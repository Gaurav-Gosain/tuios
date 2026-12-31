package app

import "testing"

func TestNavigatorFindsSessionNameAfterPaneLoad(t *testing.T) {
	m := openNavOS(t)
	nav := &m.navigator
	nav.sessions = []navSession{{Host: "build", Name: "zulu", Title: "Work"}}
	m.NavigatorSetQuery("zulu")
	if rows := m.navigatorRows(); len(rows) != 1 || rows[0].Kind != navRowSession {
		t.Fatalf("got rows %v before the load, want the session", rows)
	}
	m.ApplyNavigatorLoaded(NavigatorLoadedMsg{Gen: nav.gen, Sessions: []navSession{
		{Host: "build", Name: "zulu", Panes: []navPane{{ID: "p", Name: "logs", Workspace: 1}}},
	}})
	for _, query := range []string{"zulu", "Work"} {
		m.NavigatorSetQuery(query)
		if rows := m.navigatorRows(); len(rows) != 1 || rows[0].Kind != navRowPane {
			t.Errorf("got rows %v for %q after the load, want the pane", rows, query)
		}
	}
}
