package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// rawWrites runs cmd and every command batched in it, and returns what they
// write to the terminal. A command that waits, such as a tick, is left behind.
func rawWrites(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(200 * time.Millisecond):
		return ""
	}
	switch msg := msg.(type) {
	case tea.RawMsg:
		return fmt.Sprint(msg.Msg)
	case tea.BatchMsg:
		var out strings.Builder
		for _, c := range msg {
			out.WriteString(rawWrites(c))
		}
		return out.String()
	}
	return ""
}

// TestHostThatDeniesPixelMouseIsPutBackInCells covers a terminal that turns
// 1016 on and answers the DECRQM for it as if it were off. iTerm2 up to 3.7.10
// does. tuios then read pixel reports as cells, so a pointer near the top left
// acted on the far right of the screen.
//
// The positive half is a terminal that answers truthfully: 1016 stays on and
// its reports are converted.
func TestHostThatDeniesPixelMouseIsPutBackInCells(t *testing.T) {
	for _, tc := range []struct {
		name    string
		answer  ansi.ModeSetting
		release bool
	}{
		{"set", ansi.ModeSet, false},
		{"not recognized", ansi.ModeNotRecognized, true},
		{"reset", ansi.ModeReset, true},
		{"permanently reset", ansi.ModePermanentlyReset, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			win := newTestWindow(t, "pixel-mouse", 40, 10)
			_, _ = win.Terminal.Write([]byte("\x1b[?1003h\x1b[?1006h\x1b[?1016h"))
			m := newTestOS(win)
			m.Client = ClientLocal
			m.CurrentWorkspace = win.Workspace
			m.Width, m.Height = 187, 48
			withSpyInputHandler(t)

			_, cmd := m.Update(tea.MouseMotionMsg{X: 1, Y: 1})
			if got := rawWrites(cmd); !strings.Contains(got, hostPixelMouseOn) {
				t.Fatalf("a pane in SGR-pixel mode did not turn 1016 on in the terminal, wrote %q", got)
			}

			m.Update(uv.CellSizeEvent{Width: 8, Height: 17})
			_, cmd = m.Update(tea.ModeReportMsg{Mode: ansi.ModeMouseExtSgrPixel, Value: tc.answer})
			got := rawWrites(cmd)
			if released := strings.Contains(got, hostPixelMouseRelease); released != tc.release {
				t.Fatalf("after the answer tuios wrote %q, want 1016 turned off = %v", got, tc.release)
			}

			// The terminal reports cell (20, 5) in the mode it is now in.
			sent := tea.MouseClickMsg{X: 20, Y: 5, Button: tea.MouseLeft}
			if !tc.release {
				sent.X, sent.Y = 20*8+3, 5*17+3
			}
			click, ok := FilterMouseMotion(m, sent).(tea.MouseClickMsg)
			if !ok || click.X != 20 || click.Y != 5 {
				t.Errorf("a click on cell (20, 5) was read as %+v", click)
			}

			// A terminal that said no is not asked again.
			_, cmd = m.Update(tea.MouseMotionMsg{X: 2, Y: 2})
			if got := rawWrites(cmd); strings.Contains(got, hostPixelMouseOn) {
				t.Errorf("tuios asked for 1016 again: %q", got)
			}
		})
	}
}
