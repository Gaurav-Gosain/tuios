package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestPaneMenuDoesNotFollowReusedIndex(t *testing.T) {
	m := &OS{Width: 120, Height: 40, Settings: config.Global, CurrentWorkspace: 1, Windows: []*terminal.Window{{ID: "first", Workspace: 1}, {ID: "second", Workspace: 1}}}
	m.OpenPaneMenu()
	if got := m.ContextMenuSelectedActionAt(t, "minimize_window"); got != "minimize_window" {
		t.Fatal("The menu ignored the original pane.")
	}
	m.ClearMenuTarget()
	m.Windows = m.Windows[1:]
	if got := m.ContextMenuSelectedActionAt(t, "minimize_window"); got != "" || m.menuFrom != nil {
		t.Fatal("The menu selected a different pane.")
	}
}
