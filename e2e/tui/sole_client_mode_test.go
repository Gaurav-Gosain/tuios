package tuie2e

import "testing"

func TestSoleClientModeTargetsAttachedSession(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	mustCLI(t, base, "new", "shown", "--detach")
	term := attachIn(t, base, "shown", startOpts{})
	mustCLI(t, base, "new", "after", "--detach")
	if got := soleClientMode(term); got != "window_management" {
		t.Fatalf("mode after creating a detached session = %q, want window_management", got)
	}
}
