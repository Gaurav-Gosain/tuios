package vt

import (
	"fmt"
	"testing"
)

// TestLeavingTheAltScreenClearsEveryAltMode enters the alternate screen with
// one mode and leaves it with another.
func TestLeavingTheAltScreenClearsEveryAltMode(t *testing.T) {
	for _, on := range []int{47, 1047, 1049} {
		for _, off := range []int{47, 1047, 1049} {
			e := NewEmulator(20, 5)
			_, _ = fmt.Fprintf(e, "\x1b[?%dh", on)
			if !e.IsAltScreen() {
				t.Fatalf("mode %d did not show the alternate screen", on)
			}
			_, _ = fmt.Fprintf(e, "\x1b[?%dl", off)
			if e.IsAltScreen() {
				t.Errorf("entered with %d and left with %d: the main screen shows, but the pane reads as a full-screen program", on, off)
			}
		}
	}
}
