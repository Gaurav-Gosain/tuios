//go:build ghostty

package vt

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestGhosttyScrollbackSelectionEnds copies history lines and compares them
// with the pure emulator. The read holds the terminal's lock, so a call in it
// that takes the lock again never comes back. The limit turns that into a
// failure.
func TestGhosttyScrollbackSelectionEnds(t *testing.T) {
	var in strings.Builder
	for i := range 40 {
		fmt.Fprintf(&in, "line %d\r\n%s\r\n%s日本\r\n", i, strings.Repeat("w", 25), strings.Repeat("p", 9))
	}
	for _, alt := range []bool{false, true} {
		t.Run(fmt.Sprintf("alt=%v", alt), func(t *testing.T) {
			g := NewWithScrollback(10, 4, 1000)
			pure := NewEmulator(10, 4)
			defer pure.Close()
			text := in.String()
			if alt {
				text += "\x1b[?1049h"
			}
			got := make(chan string, 1)
			go func() {
				_, _ = g.Write([]byte(text))
				var b strings.Builder
				g.AppendScrollbackSelection(&b, 0, 2, g.ScrollbackLen()-1, 5)
				got <- b.String()
			}()
			_, _ = pure.Write([]byte(text))
			var want strings.Builder
			pure.AppendScrollbackSelection(&want, 0, 2, pure.ScrollbackLen()-1, 5)
			select {
			case s := <-got:
				defer g.Close()
				if s != want.String() {
					t.Errorf("got %q\nwant %q", s, want.String())
				}
				if !strings.Contains(s, strings.Repeat("w", 25)) || !strings.Contains(s, strings.Repeat("p", 9)+"日本") {
					t.Errorf("the wrapped lines are not joined: %q", s)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("AppendScrollbackSelection did not come back in 10 seconds")
			}
		})
	}
}
