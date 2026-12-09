package tuie2e

import (
	"fmt"
	"strings"
	"testing"
)

// TestSetPaneGrantsRefusesAPaneItCannotPlace runs set-pane-grants from a
// process that has the environment of a pane (TUIOS_SOCKET) but is in no pane,
// as a process that left its pane is. The daemon reads such a process as a
// pane, and must not take it for the person: it must not give a pane admin.
// The person, from a terminal outside tuios, gives the same grants, as a
// control.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "set-pane-grants from a
// pane tuios cannot place").
func TestSetPaneGrantsRefusesAPaneItCannotPlace(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "work"
	mustCLI(t, base, "new", sess, "--detach")
	waitForSessionInfo(t, base, sess)
	mustCLI(t, base, "new-window", "-s", sess, "worker", "--no-focus", "--grants", "read")
	var report strings.Builder

	out, err := tuiosCLIInDir(t, base, workDirIn(t, base), []string{"TUIOS_SOCKET=" + hubSocket(base)}, "set-pane-grants", "-s", sess, "-w", "worker", "--grants", "admin")
	fmt.Fprintf(&report, "a process with the environment of a pane gives admin:\n%s\n", out)
	if err == nil || !strings.Contains(out, "cannot find which pane") {
		t.Fatalf("ASSERTION: a process that left its pane set grants as the person: %v\n%s", err, out)
	}
	out = mustCLI(t, base, "call", "set-pane-grants", `{"session":"work","window":"worker","grants":["admin"]}`)
	fmt.Fprintf(&report, "control: the person gives admin:\n%s\n", out)
	if !strings.Contains(out, `"previous":["read"]`) || !strings.Contains(out, `"grants":["admin"]`) {
		t.Fatalf("ASSERTION: the pane did not hold read before the person gave admin, or the person could not give it:\n%s", out)
	}
	saveText(t, "set-pane-grants-unplaced", report.String())
}
