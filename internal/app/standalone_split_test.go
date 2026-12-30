package app

import "testing"

func TestLocalPaneClearsSplitNotice(t *testing.T) {
	m := newStartupOS(t, false, false)
	defer closeWindows(m)
	m.SplitFocusedVertical()
	if len(m.Notifications) != 1 || m.Notifications[0].Message != splitNeedsPane {
		t.Fatal("expected a request to open a pane")
	}
	m.AddWindow("")
	if m.GetFocusedWindow() == nil {
		t.Fatal("no pane opened")
	}
	for _, n := range m.Notifications {
		if n.Message == splitNeedsPane {
			t.Fatal("the dock still asks for a pane")
		}
	}
}
