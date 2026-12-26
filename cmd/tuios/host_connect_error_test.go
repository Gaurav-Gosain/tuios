package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestHostConnectErrorShowsHowToStartTheDaemon(t *testing.T) {
	const start = "tuios hosts test lab --start"
	err := &session.HostConnectError{
		Host: "lab", Code: session.ErrVerbHostUnreachable,
		Message: "The daemon on lab is not running.",
		Hint:    &session.VerbHint{Command: start},
	}
	got := explainHostConnectError("lab", err).Error()
	if !strings.Contains(got, start) || strings.Contains(got, "--ssh") {
		t.Errorf("want the command to start the daemon, got %q", got)
	}
}
