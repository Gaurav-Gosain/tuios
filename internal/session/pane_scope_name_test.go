package session

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/panescope"
)

// TestALiveUpgradeKeepsTheScopeNames: a live upgrade does not call Start. The
// new daemon only pins the socket path of the old one, and it must still know
// the scopes of the old panes as its own.
func TestALiveUpgradeKeepsTheScopeNames(t *testing.T) {
	_, sock := startTestDaemon(t)
	want := panescope.Name(4711)
	panescope.Own("/run/another/tuios.sock")
	if panescope.Name(4711) == want {
		t.Fatalf("two daemons name a scope %q", want)
	}
	NewDaemon(&DaemonConfig{Version: "test"}).manager.SetSocketPath(sock)
	if got := panescope.Name(4711); got != want {
		t.Errorf("ASSERTION: after the upgrade a scope is %q, want %q as before", got, want)
	}
}
