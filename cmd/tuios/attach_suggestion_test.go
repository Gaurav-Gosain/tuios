package main

import (
	"strings"
	"testing"
)

func TestMissingSessionHasTwoCloseNames(t *testing.T) {
	got := explainMissingSession("logs", []string{"logs2", "log"}).Error()
	if strings.Contains(got, "tuios attach ") || !strings.Contains(got, "tuios ls") || !strings.Contains(got, "log, logs2") {
		t.Errorf("expected both names without a guess, got %s", got)
	}
}

func TestMissingSessionSuggestsAttach(t *testing.T) {
	for _, tc := range []struct{ typed, name, want string }{
		{"log", "logs", "tuios attach logs"},
		{"app log", "app logs", "tuios attach 'app logs'"},
		{"-log", "-logs", "tuios attach -- -logs"},
	} {
		got := explainMissingSession(tc.typed, []string{tc.name}).Error()
		if !strings.Contains(got, tc.want) || strings.Contains(got, "tuios new ") {
			t.Errorf("want %q for a close match, got %s", tc.want, got)
		}
	}
	if got := explainMissingSession("log", nil).Error(); !strings.Contains(got, "tuios new log") {
		t.Errorf("no session exists: %s", got)
	}
}

func TestMissingSessionPrintsCreateCommand(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"api logs", "tuios new 'api logs'"},
		{"-build", "tuios new -- -build"},
		{"team's log", "tuios new 'team'\\''s log'"},
	} {
		for _, names := range [][]string{nil, {"unrelated"}} {
			got := explainMissingSession(tc.name, names).Error()
			if !strings.Contains(got, tc.want) {
				t.Errorf("want %q, got %q", tc.want, got)
			}
		}
	}
}

func TestMissingSessionPrintsRestoreCommand(t *testing.T) {
	seedSavedSessions(t, "api logs")
	got := explainMissingSession("api logs", nil).Error()
	if !strings.Contains(got, "tuios resurrect 'api logs'") || strings.Contains(got, "tuios new ") {
		t.Errorf("want the command to restore the saved session, got %q", got)
	}
}
