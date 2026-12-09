package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// TestHostSessionRowsAreTitledLikeTheAttachedMachines is #3037: a session on
// another machine whose name tuios made up is titled by its agent pane or its
// directory, as the attached machine's sessions are, not by "session-N". A
// name a person chose still wins over the directory.
func TestHostSessionRowsAreTitledLikeTheAttachedMachines(t *testing.T) {
	m := sidebarTestOS(t, 120, 40, "left")
	m.applyFederationSnapshot(FederationHostsMsg{
		Configured: 1,
		Snapshot: FederationSnapshot{Hosts: []FederationHost{
			{Name: "build", Status: string(federation.StatusUp), Sessions: []FederationSession{
				{Name: "session-0", Dir: "talks", Branch: "main"},
				{Name: "session-1", Dir: "talks", AgentTitle: "Fix the login bug"},
				{Name: "session-2", Dir: "talks", DisplayName: "slides"},
				{Name: "api", Dir: "talks", Branch: "dev"},
				{Name: "session-3"},
			}},
		}},
	})

	want := map[string]struct{ title, branch string }{
		"session-0": {"talks", "main"},
		"session-1": {"Fix the login bug", ""},
		"session-2": {"slides", ""},
		"api":       {"api", "dev"},
		"session-3": {"session-3", ""},
	}
	got := 0
	for _, n := range m.hostGroupNodes() {
		w, ok := want[strings.TrimPrefix(n.ID, hostNodeID("build")+":")]
		if !ok {
			continue
		}
		got++
		if n.Title != w.title || n.Branch != w.branch {
			t.Errorf("ASSERTION: row %s is titled %q on branch %q, want %q on %q", n.ID, n.Title, n.Branch, w.title, w.branch)
		}
	}
	if got != len(want) {
		t.Fatalf("ASSERTION: found %d of the %d host session rows", got, len(want))
	}
}
