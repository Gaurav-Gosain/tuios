package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
)

// TestAgentsPageDoesNotWaitForIntegrationStatus draws Settings > Agents with
// a tuios whose integration status takes two seconds, as the hook socket
// probe can. A drag on the scrollbar draws a frame per pointer move, so no
// frame may wait for the command.
//
// How this could pass wrongly: the page could skip the status read
// altogether. The fake tuios writes a file when it runs, and the test waits
// for that file, so the read must still start.
func TestAgentsPageDoesNotWaitForIntegrationStatus(t *testing.T) {
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	fake := filepath.Join(dir, "tuios")
	script := "#!/bin/sh\ntouch '" + ran + "'\nsleep 2\necho '[]'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	prev := cli.Tuios
	cli.Tuios = fake
	t.Cleanup(func() { cli.Tuios = prev })

	a := &App{}
	tester := ui.NewTester(func(c *ui.Context) { a.agentsPage(c, paletteFor(c)) }, 640, 480)
	start := time.Now()
	for range 10 {
		tester.Frame()
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("ASSERTION: 10 frames of the agents page took %v; a frame waits for tuios integration status", took)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ran); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ASSERTION: the agents page never read the integration status")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
