package session

import (
	"testing"
	"time"
)

func TestVisibleScreensGoWithRemoteAttach(t *testing.T) {
	d, socket := startTestDaemon(t)
	s := makeSessionWithWindow(t, d, "cold")
	if _, err := s.AddDaemonWindow("Second", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddDaemonWindow("Hidden", nil); err != nil {
		t.Fatal(err)
	}
	s.stateMu.Lock()
	s.state.Windows[2].Workspace = 2
	s.stateMu.Unlock()
	rec := remoteThrough(t, socket)
	c := NewTUIClient()
	c.EarlyAttach = &EarlyAttach{Name: "cold"}
	c.EarlyScreens = []string{VisibleWorkspaceScreens}
	if err := c.Connect("test", 80, 24); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if sent := rec.firstTypes(t); len(sent) != 3 || sent[0] != MsgHello || sent[1] != MsgAttach || sent[2] != MsgGetTerminalState {
		t.Fatalf("Before reading the welcome, sent %v", sent)
	}
	state, err := c.AttachSession("cold", false, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	c.StartReadLoop()
	screens := c.TakeEarlyScreens(3 * time.Second)
	for _, w := range state.Windows {
		visible := w.Workspace == state.CurrentWorkspace && !w.Minimized
		if (screens[w.PTYID] != nil) != visible {
			t.Fatalf("Pane %s visible %t, got %d early screens", w.PTYID, visible, len(screens))
		}
	}
	if len(screens) != 2 {
		t.Fatalf("Got %d screens, want two visible panes", len(screens))
	}
}
