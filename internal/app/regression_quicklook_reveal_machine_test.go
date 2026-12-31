package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestQuickLookRevealKeepsThePreviewMachine(t *testing.T) {
	for _, tc := range []struct {
		free       bool
		host, rail string
	}{
		{true, "build", ""}, {false, "build", ""}, {false, "", "build"}, {false, "build", "stage"},
	} {
		m := &OS{Settings: config.Global, Width: 140, Height: 40}
		m.sidebarDrawing, m.sidebarDrawingWidth = true, 32
		m.filesView.Show = 1
		m.filesView.Origin = "pane"
		m.Windows = []*terminal.Window{{ID: "pane", Host: tc.rail}}
		target := quickLookTarget{host: tc.host, path: "/proj/notes.txt", name: "notes.txt"}
		m.quickLook = quickLookState{open: true, inside: true, files: !tc.free, free: tc.free, target: target}
		if cmd := m.QuickLookRevealInRail(); cmd != nil || m.filesView.Loading || m.sidebarFollowFile || !m.quickLook.inside {
			t.Fatalf("The preview on %q requested a listing on %q.", tc.host, tc.rail)
		}
	}
	m := &OS{}
	m.filesView.Show = 1
	m.quickLook = quickLookState{open: true, inside: true, walked: true, target: quickLookTarget{path: "/proj/notes.txt", name: "notes.txt"}}
	if m.QuickLookRevealInRail() == nil || !m.sidebarFollowFile || m.sidebarFollowFileName != "notes.txt" {
		t.Fatal("Cannot reveal the file on the same machine.")
	}
}
