package app

import (
	"strings"
	"testing"
)

func TestHelpSearchReattach(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.IsDaemonSession = true
	m.Client = ClientLocal
	m.HelpSearchMode = true
	m.SetHelpSearchQuery("reattach")
	out, _ := m.RenderHelpMenu()
	if text := kitPlain(m, "help", out); !strings.Contains(text, "tuios attach NAME") {
		t.Errorf("no command to return to the session:\n%s", text)
	}
	m.AttachedHost = "remote"
	out, _ = m.RenderHelpMenu()
	if text := kitPlain(m, "help", out); strings.Contains(text, "tuios attach NAME") {
		t.Errorf("a local command appears for a remote session:\n%s", text)
	}
}
