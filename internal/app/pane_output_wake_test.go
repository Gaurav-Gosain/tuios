package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

// Hold View until the writer has applied the last output of an idle pane.
// No maintenance tick can rescue the frame. The pane must wake the client.
func TestPaneOutputBetweenWakeAndView(t *testing.T) {
	data := make(chan struct{}, 1)
	w := terminal.NewDaemonWindow("test", "test", 0, 0, 60, 20, 0, "pty", data, 100)
	defer w.Close()
	m := newTestOS(w)
	m.Width, m.Height = 80, 24
	m.PTYDataChan = data
	m.CurrentWorkspace, w.Workspace = 1, 1
	m.frameRate.idle = true
	m.Settings.SidebarEnabled = false
	m.View()
	m.emulatorReleasePending = false
	m.Update(TickerMsg(time.Now()))
	if !m.tick.due.IsZero() {
		t.Fatalf("The idle pane has a tick at %v.", m.tick.due)
	}
	w.WriteOutputAsync([]byte("GIF-2"))
	w.DrainPendingOutput()
	m.View()
	select {
	case <-data:
		m.Update(PTYDataMsg{})
	case <-time.After(2 * time.Second):
		t.Fatal("The pane did not wake the client.")
	}
	if !strings.Contains(m.View().Content, "GIF-2") {
		t.Fatal("The client did not draw the last line.")
	}
}
