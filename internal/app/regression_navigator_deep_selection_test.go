package app

import "testing"

func TestNavigatorKeepsSelectedPaneAfterDeepMatch(t *testing.T) {
	m := openNavOS(t)
	nav := &m.navigator
	nav.sessions = []navSession{{Name: "work", Title: "work", Panes: []navPane{{ID: "a"}, {ID: "b"}, {ID: "c"}}}}
	s := &nav.sessions[0]
	s.Panes[1].setText([]string{"needle"})
	s.Panes[2].setText([]string{"needle"})
	m.NavigatorSetQuery("needle")
	if n := m.NavigatorRowCount(); n != 2 {
		t.Fatalf("got %d recent matches, want 2", n)
	}
	m.NavigatorSelect(1)
	before, ok := m.navigatorSelectedKey()
	if !ok {
		t.Fatal("The navigator has no selected pane.")
	}
	m.ApplyNavigatorDeep(NavigatorDeepMsg{
		Gen: nav.deepGen, Query: "needle",
		Hits: map[string]string{navDeepKey(m.navMachine(s), s.Name, "a"): "needle"},
	})
	if got, ok := m.navigatorSelectedKey(); !ok || got != before || nav.list.Cursor != 2 {
		t.Fatalf("got key %q at index %d, want %q at index 2", got, nav.list.Cursor, before)
	}
}

func TestNavigatorTakesTheBetterLateMatch(t *testing.T) {
	m := openNavOS(t)
	nav := &m.navigator
	nav.sessions = []navSession{{Name: "work", Title: "work", Panes: []navPane{{ID: "a", Name: "n-e-e-d-l-e"}, {ID: "b", Name: "logs"}}}}
	s := &nav.sessions[0]
	m.NavigatorSetQuery("needle")
	if n := m.NavigatorRowCount(); n != 1 {
		t.Fatalf("got %d matches by name, want 1", n)
	}
	m.ApplyNavigatorDeep(NavigatorDeepMsg{
		Gen: nav.deepGen, Query: "needle",
		Hits: map[string]string{navDeepKey(m.navMachine(s), s.Name, "b"): "needle"},
	})
	if r := m.navigatorRows()[nav.list.Cursor]; s.Panes[r.Pane].ID != "b" {
		t.Fatalf("the selection stays on %q", s.Panes[r.Pane].Name)
	}
}
