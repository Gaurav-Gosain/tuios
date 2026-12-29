package terminal

import (
	"bytes"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestReplacementKeepsTheFirstLineAndResize(t *testing.T) {
	w := memoryWindow(t, "replacement", 26, 8, 40)
	const chunks = 3700
	block := bytes.Repeat([]byte("\r"), 64)
	for range 8 {
		held, resume := make(chan struct{}), make(chan struct{})
		release := sync.OnceFunc(func() { close(resume) })
		t.Cleanup(release)
		w.AfterOutput(func() { close(held); <-resume })
		select {
		case <-held:
		case <-time.After(5 * time.Second):
			t.Fatal("The writer did not reach the marker.")
		}
		for range chunks {
			w.WriteOutputAsync(block)
		}
		release()
		deadline := time.Now().Add(5 * time.Second)
		for w.queuedBytes.Load() > int64((chunks-4)*len(block)) {
			if time.Now().After(deadline) {
				t.Fatal("The writer did not take the batch.")
			}
			runtime.Gosched()
		}
		w.DiscardPendingOutput()
		w.ResizeEmulatorToSnapshot(24, 6)
		w.WriteOutput([]byte("\x1b[2J\x1b[Hframe\r\n"))
		w.WriteOutputAsync([]byte("first\r\n"))
		w.ResizeFromStream(15, 8)
		drainWithin(t, w, 5*time.Second)
		w.WriteOutputAsync([]byte("last"))
		drainWithin(t, w, 5*time.Second)
		if got := paneLines(w); !slices.Equal(got, []string{"frame", "first", "last"}) {
			t.Fatalf("lines after the frame = %q", got)
		}
		if x, y := w.Terminal.Width(), w.Terminal.Height(); x != 15 || y != 8 {
			t.Fatalf("size after the frame = %d by %d, want 15 by 8", x, y)
		}
	}
}
