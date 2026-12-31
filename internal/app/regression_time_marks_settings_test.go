package app

import "testing"

func TestTimeMarksCanReadAfterSettingsChange(t *testing.T) {
	m := &OS{}
	m.timeMarks.panes = map[string]*paneTimeMarks{"pane": {inFlight: true}}
	m.Settings.TimeMarks = false
	m.handleTimeMarksMsg(timeMarksMsg{window: "pane"})
	m.Settings.TimeMarks = true
	if p := m.timeMarks.panes["pane"]; p != nil && p.inFlight {
		t.Fatal("The pane still waits for a reply that arrived.")
	}
}
