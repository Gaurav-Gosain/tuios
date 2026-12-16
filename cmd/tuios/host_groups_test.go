package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestHostListNamesMissingGroups(t *testing.T) {
	raw := []byte(`{"hosts":[{"host":"box","addr":"me@box","status":"up","groups_missing":["docker","video"]},{"host":"other","addr":"me@other","status":"up"}],"total":2}`)
	var b bytes.Buffer
	if err := printHostList(&b, raw, 0); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "box: you joined the groups docker, video after the daemon on box started.") ||
		!strings.Contains(out, "log in to box again and run: tuios restart-server") {
		t.Fatalf("the listing does not name the missing groups:\n%s", out)
	}
	if strings.Contains(out, "other: you joined") {
		t.Fatalf("the listing names groups for a host that lacks none:\n%s", out)
	}
}

func TestHostDaemonGoneIsNotAProtocolMismatch(t *testing.T) {
	err := explainHostConnectError("box", &session.HostHandshakeError{Host: "box", Err: io.EOF})
	var diag *diagnosticError
	if !errors.As(err, &diag) {
		t.Fatalf("got %T, want a diagnosticError", err)
	}
	text := err.Error()
	if strings.Contains(text, "protocol") || strings.Contains(text, "PID") {
		t.Fatalf("a closed connection reads as a protocol problem:\n%s", text)
	}
	if !strings.Contains(diag.Fix, "tuios hosts sync box --start") {
		t.Fatalf("the fix does not say how to start the daemon: %q", diag.Fix)
	}
}
