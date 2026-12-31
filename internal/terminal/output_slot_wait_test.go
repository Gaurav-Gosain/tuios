package terminal

import (
	"bytes"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ring"
	"tuios.dev/vt"
)

func TestFullQueuePreservesBytesAndResize(t *testing.T) {
	for _, resizeFirst := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			w := &Window{Terminal: vt.NewEmulator(24, 6), outputQ: newOutputQueue(), outputDone: make(chan struct{})}
			defer w.Close()
			for range ring.QueueSlots {
				w.WriteOutputAsync([]byte("\r"))
			}
			done := make(chan struct{})
			go func() {
				if resizeFirst {
					w.ResizeFromStream(15, 8)
				}
				w.WriteOutputAsync([]byte("first\r\n"))
				if !resizeFirst {
					w.ResizeFromStream(15, 8)
				}
				w.WriteOutputAsync([]byte("last"))
				close(done)
			}()
			synctest.Wait()
			go w.outputWriter()
			<-done
			w.DrainPendingOutput()
			if got := paneLines(w); !slices.Equal(got, []string{"first", "last"}) {
				t.Errorf("resize first = %t, lines = %q", resizeFirst, got)
			}
			if x, y := w.Terminal.Width(), w.Terminal.Height(); x != 15 || y != 8 {
				t.Errorf("resize first = %t, size = %d by %d, want 15 by 8", resizeFirst, x, y)
			}
		})
	}
}

func TestReplacementReleasesBlockedOutput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &Window{outputQ: newOutputQueue(), outputDone: make(chan struct{})}
		defer w.Close()
		for range ring.QueueSlots {
			w.WriteOutputAsync([]byte("\r"))
		}
		done := make(chan struct{})
		go func() { w.ResizeFromStream(15, 8); close(done) }()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("The resize did not wait for room.")
		default:
		}
		w.DiscardPendingOutput()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("The cancelled resize still waits for room.")
		}
	})
}

func TestOneWriteCanExceedTheQueueByteLimit(t *testing.T) {
	previous := maxQueuedBytes
	maxQueuedBytes = 8
	t.Cleanup(func() { maxQueuedBytes = previous })
	w := memoryWindow(t, "split", 40, 6, 10)
	done := make(chan struct{})
	go func() { w.WriteOutputAsync(bytes.Repeat([]byte("abcd"), 5)); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("The write never fit into the queue.")
	}
	drainWithin(t, w, 5*time.Second)
	if got := paneLines(w); !slices.Equal(got, []string{"abcdabcdabcdabcdabcd"}) {
		t.Fatalf("split write = %q", got)
	}
}
