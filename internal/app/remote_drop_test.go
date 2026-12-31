package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestRemotePaneDropRoutes(t *testing.T) {
	m := sidebarTestOS(t, 112, 30, "left")
	m.Client = ClientLocal
	m.UserConfig = config.DefaultConfig()
	m.UserConfig.Panes.DragAndDrop = true
	m.UserConfig.Panes.DragAndDropDesktop = true
	for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		t.Setenv(key, "")
	}
	w := m.Windows[0]
	for _, tc := range []struct {
		pane, client            string
		protocol, bridge, paste bool
	}{
		{"", "", true, true, false},
		{"build", "", false, true, true},
		{"", "build", false, false, true},
		{"other", "build", false, false, false},
	} {
		w.Host, m.AttachedHost = tc.pane, tc.client
		paste := m.probeDrop(dropAsk{host: w.Host, text: "/tmp/demo.txt"}) != nil
		if m.dndPaneLocal(w) != tc.protocol || m.dndHostWanted() != tc.bridge || paste != tc.paste {
			t.Errorf("pane %q client %q: protocol %t bridge %t paste %t", tc.pane, tc.client, m.dndPaneLocal(w), m.dndHostWanted(), paste)
		}
	}
}
