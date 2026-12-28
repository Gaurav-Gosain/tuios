package restartplan

import (
	"strings"
	"testing"
)

func TestRestartWarnsAboutDraftsAndHistory(t *testing.T) {
	d := &Daemon{State: StateRunning, Sessions: []Session{{Name: "desk"}}}
	plan := Text(Lines(&Report{Daemon: d}, ""))
	for _, want := range []string{"Only the shells stop.", "Only saved history returns.", "Save drafts and output"} {
		if !strings.Contains(plan, want) {
			t.Errorf("missing %q in plan:\n%s", want, plan)
		}
	}
}
