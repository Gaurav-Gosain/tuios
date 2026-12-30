package app

import (
	"slices"
	"testing"
)

func TestHelpSearchTab(t *testing.T) {
	m := newNarrowOS(t, 96, 25)
	m.Settings.Simple = true
	m.dockWorkspaceHits = []dockWorkspaceHit{{Workspace: 1}, {Workspace: 0}}
	rows := SearchBindings("new tab", m.HelpCategories())
	if len(rows) == 0 || !slices.Contains(rows[0].Keys, "click + beside the tabs") {
		t.Fatalf("missing the new tab button: %v", rows[:min(2, len(rows))])
	}
	m.dockWorkspaceHits = m.dockWorkspaceHits[:1]
	for _, row := range SearchBindings("new tab", m.HelpCategories()) {
		if slices.Contains(row.Keys, "click + beside the tabs") {
			t.Error("offered a missing button")
		}
	}
}
