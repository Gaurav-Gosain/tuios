//go:build unix

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUpgradeCheckLegacySessionState(t *testing.T) {
	serveOldDaemon(t, "0.13.3", "daemon-upgrade")
	bin := tuiosReading(t, "[2,5]")
	for _, asJSON := range []bool{false, true} {
		var out strings.Builder
		if err := runDaemonUpgradeCheck(&out, bin, asJSON); err != nil {
			t.Fatal(err)
		}
		text := out.String()
		if asJSON {
			var reply struct{ Warnings []string }
			if err := json.Unmarshal([]byte(text), &reply); err != nil {
				t.Fatal(err)
			}
			text = strings.Join(reply.Warnings, " ")
		}
		for _, want := range []string{"1,000 scrollback rows", "current session names", "activity times", "close_on_exit"} {
			if !strings.Contains(text, want) {
				t.Errorf("JSON %v: missing %q in %s", asJSON, want, out.String())
			}
		}
	}
}

func TestUpgradeCheckCurrentSessionNames(t *testing.T) {
	serveDaemonVersion(t, "0.14.0", 5, "daemon-upgrade")
	bin := tuiosReading(t, "[2,5]")
	for _, asJSON := range []bool{false, true} {
		var out strings.Builder
		if err := runDaemonUpgradeCheck(&out, bin, asJSON); err != nil {
			t.Fatal(err)
		}
		text := out.String()
		if !strings.Contains(text, "current session names") || strings.Contains(text, "1,000 scrollback rows") || strings.Contains(text, "close_on_exit") {
			t.Errorf("unexpected upgrade advice: %s", text)
		}
	}
}
