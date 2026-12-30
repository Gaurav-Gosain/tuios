package main

import (
	"strings"
	"testing"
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
	err := ensureAttachTargetWith(client, "logs")
	if err == nil || !strings.Contains(err.Error(), "tuios attach 'api logs (night)'") || strings.Contains(err.Error(), "Did you mean") {
		t.Fatalf("expected the command for the renamed session, got %v", err)
	}
	create("logs")
	if err := ensureAttachTargetWith(client, "logs"); err != nil {
		t.Fatalf("a new session owns the old name: %v", err)
	}
}
