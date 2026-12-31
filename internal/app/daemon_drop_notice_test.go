package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestReattachAfterDropDoesNotAnnounceRestart(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.DaemonClient = session.NewTUIClient()
	client := session.NewTUIClient()
	_ = client.Close()
	m.resumeOnNewDaemon(client, &session.SessionState{}, nil)
	if len(m.Notifications) == 0 {
		t.Fatal("missing reattach notice")
	}
	text := m.Notifications[len(m.Notifications)-1].Message
	if strings.Contains(text, "restarted") || !strings.Contains(text, "reattached") {
		t.Errorf("notice after a lost connection: %q", text)
	}
}
