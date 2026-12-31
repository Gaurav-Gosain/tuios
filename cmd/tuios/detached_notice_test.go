package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
)

func TestDetachedSessionPrintsAttachCommand(t *testing.T) {
	startSubscribeDaemon(t)
	for _, tc := range []struct{ name, want string }{
		{"api logs", "tuios attach 'api logs'"},
		{"-build", "tuios attach -- -build"},
	} {
		var err error
		out := captureStdout(t, func() {
			err = runNewSessionDetached(tc.name)
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, tc.want) {
			t.Errorf("want %q, got %q", tc.want, out)
		}
	}
}

func TestDetachShowsHowToReturn(t *testing.T) {
	for _, tc := range []struct{ host, name, want string }{
		{"", "build log", "attach 'build log'"},
		{"lab", "-build", "attach --host lab -- -build"},
	} {
		out := captureStdout(t, func() {
			if err := reportSessionExit(tc.name, tc.host, app.ExitDetached, false); err != nil {
				t.Fatal(err)
			}
		})
		if !strings.Contains(out, tc.want) {
			t.Errorf("missing return command %q in %q", tc.want, out)
		}
	}
	out := captureStdout(t, func() {
		_ = reportSessionExit("gone", "", app.ExitNormal, true)
	})
	if strings.Contains(out, "attach") {
		t.Errorf("offered to attach to a killed session: %s", out)
	}
}
