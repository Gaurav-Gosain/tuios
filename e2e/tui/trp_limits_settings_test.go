package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestSettingsShowsTRPLimits opens the settings and finds the limits of the
// TRP server for one key on the Daemon page. It saves a frame of the rows.
//
// Negative control: drop the daemon.trp_* rows from the Daemon category in
// internal/app/settings.go. The rows fall back to the Advanced tab and this fails.
func TestSettingsShowsTRPLimits(t *testing.T) {
	base := t.TempDir()
	term := attachClientIn(t, base, nil)
	if err := term.SendKeys(","); err != nil {
		t.Fatalf("open settings: %v", err)
	}
	if err := term.WaitForText("Focused border color", uiTimeout); err != nil {
		t.Fatalf("the settings page never opened: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys("/"); err != nil {
		t.Fatalf("open the search: %v", err)
	}
	if err := term.Type("per key"); err != nil {
		t.Fatalf("type the search: %v", err)
	}
	err := term.WaitFor(func(s tuitest.Screen) bool {
		var typed, sessions, memory bool
		for line := range strings.SplitSeq(s.Text(), "\n") {
			typed = typed || strings.Contains(line, "per key") && strings.Contains(line, "matches")
			onDaemon := strings.Contains(line, "Daemon")
			sessions = sessions || onDaemon && strings.Contains(line, "TRP sessions per key")
			memory = memory || onDaemon && strings.Contains(line, "TRP attach memory per key")
		}
		return typed && sessions && memory
	}, uiTimeout)
	welcomeShot(t, term, "trp-limits-settings")
	if err != nil {
		t.Fatalf("ASSERTION: the settings search shows no TRP limits: %v\n%s", err, term.Snapshot())
	}
}
