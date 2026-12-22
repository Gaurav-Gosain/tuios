package tuie2e

import (
	"fmt"
	"testing"
	"time"
)

// TestDaemonUpgradeKeepsPasteBuffers sets automatic, named and binary buffers
// and upgrades the daemon. The new image must list the same buffers in the
// same order, give back the same bytes, and name the next automatic buffer
// with a number that no earlier buffer had.
func TestDaemonUpgradeKeepsPasteBuffers(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	startHandoffDaemon(t, base)
	second := copyTuios(t)
	newCommandWindow(t, base, "e2e-buffers", "anchor", false, "sh", "-c", "exec sleep 600")
	cli := func(args ...string) string {
		t.Helper()
		out, err := tuiosCLI(t, base, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	const binary = "YQD//gpi"
	cli("set-buffer", "first yank")
	cli("set-buffer", "second yank")
	cli("set-buffer", "-b", "deploy", "kubectl apply")
	_ = mustCall(t, base, "set-buffer", map[string]any{"name": "raw", "data_b64": binary})
	_ = mustCall(t, base, "delete-buffer", map[string]any{"name": "buffer1"})
	before := cli("list-buffers", "--json")

	img := helloImage(t, base)
	_ = mustCall(t, base, "test-handoff", map[string]any{"binary": second})
	awaitNewImage(t, base, img, 30*time.Second)

	if after := cli("list-buffers", "--json"); after != before {
		t.Fatalf("ASSERTION: the new daemon lists\n%s\nthe old one listed\n%s", after, before)
	}
	if got := mustCall(t, base, "show-buffer", map[string]any{"name": "raw"})["data_b64"]; got != binary {
		t.Fatalf("ASSERTION: the binary buffer came back as %v", got)
	}
	cli("set-buffer", "third yank")
	if got := mustCall(t, base, "show-buffer", map[string]any{"name": "buffer2"})["data"]; got != "third yank" {
		t.Fatalf("ASSERTION: the buffer after the upgrade is not buffer2: %v\n%s", got, cli("list-buffers"))
	}
	writeHandoffArtifact(t, map[string]any{"buffers": before, "stats": fmt.Sprint(handoffStats(t, base))})
}
