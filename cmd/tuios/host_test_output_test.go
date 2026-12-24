package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

func TestHostTestOutput(t *testing.T) {
	const upgrade = "Upgrade tuios on one of the two machines."
	for _, tc := range []struct {
		status               federation.Status
		reason, detail, want string
	}{
		{federation.StatusUp, "The host is answering.", "", "The host answers. It runs tuios dev and holds 1 session."},
		{federation.StatusIncompatible, "The control protocols differ.", upgrade, upgrade},
		{federation.StatusIncompatible, "The control protocols differ.", "Protocol 1", "Protocol 1"},
		{federation.StatusApproval, "", "", "Tailscale needs you to approve"},
		{federation.StatusNoDaemon, "No daemon.", "", "No daemon."},
		{federation.StatusNoBinary, "No binary.", "", "No binary."},
		{federation.StatusConnecting, "Connecting.", "", "Connecting."},
		{federation.StatusUnreachable, "Cannot connect.", "", "Cannot connect."},
		{federation.StatusReconnecting, "Trying again.", "", "Trying again."},
		{federation.StatusDisconnected, "Disconnected.", "", "Disconnected."},
	} {
		var out strings.Builder
		err := writeHostTest(&out, federation.HostReport{Host: "build", Status: tc.status, Reason: tc.reason, Detail: tc.detail, DaemonVersion: "dev", Sessions: 1}, false)
		if (err == nil) != (tc.status == federation.StatusUp) || strings.Count(out.String(), tc.want) != 1 || strings.Contains(out.String(), "The host is answering.") {
			t.Errorf("%s: %v, got %q", tc.status, err, out.String())
		}
	}
}
