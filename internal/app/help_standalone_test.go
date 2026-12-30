package app

import (
	"strings"
	"testing"
)

func TestHelpStandaloneExit(t *testing.T) {
	m := newNarrowOS(t, 110, 28)
	m.IsDaemonSession = false
	m.HelpSearchMode = true
	search := func(query string) string {
		m.SetHelpSearchQuery(query)
		out, _ := m.RenderHelpMenu()
		return kitPlain(m, "help", out)
	}
	if got := m.helpPaneActions(110); strings.Contains(got, "Detach") {
		t.Errorf("standalone header offers detach: %s", got)
	}
	for _, q := range []string{"detach", "reattach"} {
		if got := search(q); !strings.Contains(got, "cannot detach") || strings.Contains(got, "leave running") {
			t.Errorf("standalone search for %q:\n%s", q, got)
		}
	}
	if got := search("ctrl+b d"); !strings.Contains(got, "Enter window mode") {
		t.Errorf("missing window mode for d:\n%s", got)
	}
	m.Settings.NoWindowMode = true
	if got := search("ctrl+b d"); !strings.Contains(got, "Window mode is off") {
		t.Errorf("window mode is off:\n%s", got)
	}
	if got := search("quit"); !strings.Contains(got, "Quit tuios and close all panes") {
		t.Errorf("standalone quit can close every pane:\n%s", got)
	}
	m.IsDaemonSession = true
	if got := search("detach"); !strings.Contains(got, "Detach, leave running") || strings.Contains(got, "cannot detach") {
		t.Errorf("lost daemon detach:\n%s", got)
	}
}

func TestHelpStandaloneNewSession(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.Client = ClientLocal
	m.HelpSearchMode = true
	m.SetHelpSearchQuery("new session")
	out, _ := m.RenderHelpMenu()
	if got := kitPlain(m, "help", out); !strings.Contains(got, "without --standalone") || strings.Contains(got, "header's +") {
		t.Errorf("offered an unavailable session button:\n%s", got)
	}
	m.IsDaemonSession = true
	out, _ = m.RenderHelpMenu()
	if got := kitPlain(m, "help", out); !strings.Contains(got, "New session") || strings.Contains(got, "without --standalone") {
		t.Errorf("missing the daemon session shortcut:\n%s", got)
	}
}
