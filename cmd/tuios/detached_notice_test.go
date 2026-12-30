package main

import (
	"strings"
	"testing"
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
