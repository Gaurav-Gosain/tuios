package terminal

import (
	"sync"
	"testing"
)

// TestSendInputLeavesTheDrawingFlagsAlone: the goroutine that draws owns Dirty
// and ContentDirty, and input can come from another one. Run it with -race. A
// write of either flag in SendInput is a data race here, and the plain check
// at the end fails on it without -race too.
func TestSendInputLeavesTheDrawingFlagsAlone(t *testing.T) {
	w := &Window{ID: "input-race-0001"}
	w.Pty = &nopPty{}

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for range 1000 {
				if err := w.SendInput([]byte("x")); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Go(func() {
		for range 1000 {
			w.MarkContentDirty()
			w.ClearDirtyFlags()
		}
	})
	wg.Wait()

	if err := w.SendInput([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if w.Dirty || w.ContentDirty {
		t.Errorf("input marks the pane as changed: Dirty %v, ContentDirty %v", w.Dirty, w.ContentDirty)
	}
}
