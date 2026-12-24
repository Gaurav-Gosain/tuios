package droid

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestMachine: the machine of the walk does what the steps count on, without a
// device.
func TestMachine(t *testing.T) {
	if os.Getenv("TUIOS_BIN") == "" {
		t.Skip("set TUIOS_BIN to a built tuios")
	}
	m := startMachine(t)
	m.open("alpha")
	if !m.has("alpha") || m.has("beta") {
		t.Fatalf("the panes are %+v", m.panes())
	}
	m.run("send-text", "-s", "shop", "-w", "alpha", "echo walk $((40+2))\n")
	soon(t, "the shell answers", func() bool { return strings.Contains(m.screen("alpha"), "walk 42") })
	m.run("close-window", "-s", "shop", m.id("alpha"))
	soon(t, "the pane closes", func() bool { return !m.has("alpha") })
	m.open("writer", "claude")
	soon(t, "the agent starts", func() bool { return strings.Contains(m.screen("writer"), "agent in") })
	m.agent("writer", "idle", "", "")
	m.talks("writer", 2)
	m.asks("tester", "go test ./...")
	soon(t, "the question waits", func() bool { return strings.Contains(m.run("list-attention", "--json"), "go test") })
	if got := m.answer("tester", 0); got != "" {
		t.Fatalf("an answer before one was given: %q", got)
	}
}

func soon(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not in 20 seconds: %s", what)
		}
	}
}
