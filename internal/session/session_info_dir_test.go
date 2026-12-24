package session

import "testing"

// TestSessionInfoHasTheStartFolder: session-info gives the folder that a new
// pane opens in when the session has no panes, as a path and not as a name.
func TestSessionInfoHasTheStartFolder(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{})
	dir := t.TempDir()
	if _, verr := d.callVerb(&connState{}, "new-session", map[string]any{"name": "empty", "window": false, "cwd": dir}); verr != nil {
		t.Fatal(verr)
	}
	res, verr := d.callVerb(&connState{}, "session-info", map[string]any{"session": "empty"})
	if verr != nil {
		t.Fatal(verr)
	}
	if got := res.(map[string]any)["start_dir"]; got != dir {
		t.Fatalf("start_dir is %v, want %v", got, dir)
	}
}
