package config

import (
	"os"
	"testing"
	"time"
)

func writeInPlaceStalled(t *testing.T, path, head, rest string, stall time.Duration) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // a test file
	if err != nil {
		t.Fatalf("open config: %v", err)
	}
	defer f.Close()
	if _, err := f.WriteString(head); err != nil {
		t.Fatalf("write head: %v", err)
	}
	time.Sleep(stall)
	if _, err := f.WriteString(rest); err != nil {
		t.Fatalf("write rest: %v", err)
	}
}

const tornTail = "\n[debug]\nshow_key_events = true\n"

func wantWholeFile(t *testing.T, got watcherReport, why string) {
	t.Helper()
	if got.err != nil {
		t.Fatalf("%s: the watcher delivered an error: %v", why, got.err)
	}
	if !got.cfg.Debug.ShowKeyEvents {
		t.Fatalf("%s: the watcher delivered the file before the writer finished it", why)
	}
}

// TestWatcherWaitsForAFileCutAtALineEnd. A read in the middle of a write in
// place can stop at a line end and still parse. The daemon would drop every
// host the missing lines held, and the full file that follows would bring them
// back as changed, waiting for tuios config apply.
func TestWatcherWaitsForAFileCutAtALineEnd(t *testing.T) {
	path, reports := startWatcher(t, watcherBase)

	writeInPlaceStalled(t, path, "[appearance]\ntheme = \"nord\"\n", tornTail, configDebounce*3/2)

	wantWholeFile(t, nextReport(t, reports, "a write in place cut at a line end"), "a cut file")
}

// TestWatcherWaitsForAnEmptyFileToFill. The read can also land between the
// truncate and the first write, and an empty file is a valid config with no
// hosts in it.
func TestWatcherWaitsForAnEmptyFileToFill(t *testing.T) {
	path, reports := startWatcher(t, watcherBase)

	writeInPlaceStalled(t, path, "", watcherBase+tornTail, configDebounce*3)

	wantWholeFile(t, nextReport(t, reports, "a write in place that starts empty"), "an empty file")
}
