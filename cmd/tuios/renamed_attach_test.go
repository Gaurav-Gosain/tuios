package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestAttachAfterRenameUsesCurrentName(t *testing.T) {
	client := startSubscribeDaemon(t)
	create := func(name string) {
		t.Helper()
		if _, err := client.Call("new-session", map[string]any{"name": name, "window": false}); err != nil {
			t.Fatal(err)
		}
	}
	create("logs")
	create("log")
	current := "api logs (night)"
	if _, err := client.Call("rename-session", map[string]any{"session": "logs", "name": current}); err != nil {
		t.Fatal(err)
	}

	attachOnce := func(name string) error {
		tc := session.NewTUIClient()
		tc.EarlyAttach = &session.EarlyAttach{Name: name}
		if err := tc.ConnectWithCapabilities(version, 80, 24, nil); err != nil {
			return explainDialError(err)
		}
		defer func() { _ = tc.Close() }()
		_, err := tc.AttachSession(name, false, 80, 24)
		if err == nil {
			return nil
		}
		if target, ok := session.RenamedSessionTarget(err); ok {
			return explainRenamedSession(name, target, err)
		}
		return explainMissingSession(name, tc.AvailableSessionNames())
	}

	err := attachOnce("logs")
	if err == nil || !strings.Contains(err.Error(), "tuios attach 'api logs (night)'") || strings.Contains(err.Error(), "Did you mean") {
		t.Fatalf("expected the command for the renamed session, got %v", err)
	}
	create("logs")
	if err := attachOnce("logs"); err != nil {
		t.Fatalf("a new session owns the old name: %v", err)
	}
}
