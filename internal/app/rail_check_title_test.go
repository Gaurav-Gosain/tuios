package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

// TestRailCheckOneTitlePerFrame: an unnamed session's row shows its agent
// pane's title, and the rail key folds that title. The PTY reader sets the
// title from its own goroutine, so the key, the draw and the rail check each
// read whatever title was there at that moment. A title that landed between
// the key and the check's rebuild made the check report a stale rail ("Fix
// login redirect" cached, "Add rate limits" built), and failed
// TestRailLabelsAnUnnamedSessionByItsDirectory now and then. Now a frame
// reads each pane's title once.
//
// The title here reads "Fix login redirect" on the frame's first read and
// "Add rate limits" on every later one: the title lands right after the key.
//
// Negative control, confirmed red: with attachedAgentTitle reading w.Title()
// on each call, the check reports the session row, "Fix login redirect"
// against "Add rate limits", the report the e2e harness showed.
func TestRailCheckOneTitlePerFrame(t *testing.T) {
	m := sidebarTestOS(t, 120, 40, "left")
	m.SessionName = "session-0"
	agent := &terminal.Window{ID: "dddddddd4444", Width: 40, Height: 20, Workspace: 1, AgentState: "working", AgentHarness: "claude-code"}
	agent.SetTitle("Fix login redirect")
	m.Windows = append(m.Windows, agent)
	m.updateRailTitles()
	if got := m.sessionTitle(m.SessionName); got != "Fix login redirect" {
		t.Fatalf("the session is titled %q, not by its agent's title", got)
	}

	check := filepath.Join(t.TempDir(), "rail-check.log")
	prevPath, prevTitle := railCheckPath, railPaneTitle
	t.Cleanup(func() { railCheckPath, railPaneTitle = prevPath, prevTitle })
	m.sidebarPanelLines()

	reads := 0
	railPaneTitle = func(w *terminal.Window) string {
		if w != agent {
			return w.Title()
		}
		reads++
		if reads == 1 {
			return "Fix login redirect"
		}
		return "Add rate limits"
	}
	railCheckPath = check
	builds := m.tickStats.Rail
	m.sidebarPanelLines()
	if m.tickStats.Rail != builds {
		t.Fatal("the second frame built the rail again, so it tested no cache hit")
	}
	if b, err := os.ReadFile(check); err == nil && len(b) > 0 {
		t.Fatalf("ASSERTION: the rail check reported a stale rail when the title changed during the frame:\n%s", b)
	}
	if reads != 1 {
		t.Errorf("the frame read the agent's title %d times, want once", reads)
	}

	m.sidebarPanelLines()
	if m.tickStats.Rail == builds {
		t.Error("ASSERTION: the frame after the title changed served the cached rail")
	}
}
