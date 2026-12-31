package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestGoToRecentPaneOnAttachedMachine(t *testing.T) {
	for _, host := range []string{"", "build"} {
		m := &OS{AttachedHost: host, SessionName: "work", Windows: []*terminal.Window{{ID: "first"}, {ID: "second"}}}
		m.noteGotoPlace()
		m.FocusedWindow = 1
		m.noteGotoPlace()
		r := gotoRow{kind: gotoPane, session: "work", window: "first"}
		if got := m.gotoRecentAt(&r); got != 0 {
			t.Fatalf("The previous pane on %q has rank %d.", host, got)
		}
		r.host = "other"
		if m.gotoRecentAt(&r) != -1 {
			t.Fatal("A different machine shared the previous pane.")
		}
	}
}
