package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

// TestHostsSyncDialsATRPHost: the sync tries the address of a TRP host. Nothing
// answers there, so the note gives that reason.
func TestHostsSyncDialsATRPHost(t *testing.T) {
	target := &syncTarget{Host: federation.Host{Name: "far", Addr: "me@127.0.0.1", Transport: federation.TransportTRP, ConnectTimeout: 300 * time.Millisecond}}
	readHostDaemon(context.Background(), target)
	if target.DaemonNote == "" || strings.Contains(target.DaemonNote, "This build") {
		t.Fatalf("the note is %q", target.DaemonNote)
	}
}
