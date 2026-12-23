package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// TestSwitchTargetHost: a bare name stays on the machine where the command
// runs. Only a written local: names the machine that the client runs on.
func TestSwitchTargetHost(t *testing.T) {
	for arg, want := range map[string]string{"main": "", "local": "", "local:main": "local", "beta:main": "beta"} {
		if got := switchTargetHost(federation.ParseSessionTarget(arg)); got != want {
			t.Errorf("%s: host %q, want %q", arg, got, want)
		}
	}
}
