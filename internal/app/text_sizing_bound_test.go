package app

import (
	"fmt"
	"strings"
	"testing"
)

// TestTextSizingPlacementsAreReplacedAndBounded: a pane can print OSC 66
// (kitty text sizing) without end. The client kept a placement for each one,
// pruned almost none, and sent every kept placement to the host terminal again
// after each new one, so memory grew with the stream and the host traffic with
// its square. A placement at the same cell must replace the one there, and a
// pane must keep a bounded number, on the main screen and on the alternate
// screen.
func TestTextSizingPlacementsAreReplacedAndBounded(t *testing.T) {
	for _, alt := range []bool{false, true} {
		t.Run(fmt.Sprintf("alternate screen %v", alt), func(t *testing.T) {
			win := newTestWindow(t, "textsize-bound", 80, 30)
			m := newTestOS(win)
			m.Width, m.Height = 120, 40
			m.setupTextSizingPassthrough(win)
			write := func(s string) {
				win.LockIO()
				_, _ = win.Terminal.Write([]byte(s))
				win.UnlockIO()
			}
			if alt {
				write("\x1b[?1049h")
			}

			queued := 0
			const n = 2000
			for i := range n {
				write("\x1b[H\x1b]66;s=1;" + strings.Repeat("x", 3+i%2) + "\a")
				if i%10 == 0 {
					m.RefreshTextSizing()
					queued += len(m.TextSizingState.pendingOutput)
					m.TextSizingState.pendingOutput = nil
				}
			}
			if got := len(m.TextSizingState.placements[win.ID]); got > 1 {
				t.Errorf("ASSERTION: %d OSC 66 at one cell left %d placements, want 1", n, got)
			}
			if queued > 64<<10 {
				t.Errorf("ASSERTION: %d OSC 66 at one cell queued %d bytes for the host terminal", n, queued)
			}

			for i := range n {
				write(fmt.Sprintf("\x1b[%d;%dH\x1b]66;s=1;ab\a", i%20+1, i/20+1))
			}
			if got := len(m.TextSizingState.placements[win.ID]); got > maxTextSizingPlacements {
				t.Errorf("ASSERTION: %d OSC 66 at distinct cells left %d placements, want at most %d", n, got, maxTextSizingPlacements)
			}
		})
	}
}
