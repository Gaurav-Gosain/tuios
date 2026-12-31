package main

import (
	"io"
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

func TestHostCommandLostBeforeHello(t *testing.T) {
	err := &session.HostHandshakeError{Host: "lab", Command: true, Err: io.EOF}
	got := explainHostConnectError("lab", err).Error()
	if !strings.Contains(got, "before tuios could send the command") || !strings.Contains(got, "reconnects") || strings.Contains(got, "--start") {
		t.Fatalf("unexpected advice: %s", got)
	}
}

func TestUnknownHostDoesNotClaimAConnectionFailed(t *testing.T) {
	err := &session.HostConnectError{Host: "workshop", Code: session.ErrVerbUnknownHost, Message: "No hosts are configured."}
	got := explainHostConnectError("workshop", err).Error()
	if strings.Contains(got, "Most likely cause") || !strings.Contains(got, err.Message) || !strings.Contains(got, "tuios hosts add workshop") {
		t.Errorf("unexpected advice for an unknown host: %s", got)
	}
}
