package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
)

func TestReconnectCommandAfterDisconnect(t *testing.T) {
	for _, tc := range []struct {
		reason           app.ExitReason
		host, name, want string
	}{
		{app.ExitDaemonLost, "", "docs review", "tuios attach 'docs review'"},
		{app.ExitDaemonLost, "", "-build", "tuios attach -- -build"},
		{app.ExitDaemonLost, "", "team's log", "tuios attach 'team'\\''s log'"},
		{app.ExitHostLost, "builder", "docs review", "tuios attach --host builder 'docs review'"},
		{app.ExitHostLost, "builder", "-build", "tuios attach --host builder -- -build"},
	} {
		err := reportSessionExit(tc.name, tc.host, tc.reason, false)
		if err == nil || !strings.HasSuffix(err.Error(), tc.want) {
			t.Errorf("want the reconnect command %q, got %v", tc.want, err)
		}
	}
}
