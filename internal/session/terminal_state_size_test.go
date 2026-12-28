package session

import (
	"fmt"
	"strings"
	"testing"

	"tuios.dev/vt"
)

// TestAPaneOfLinksFitsInOneMessage: a state larger than one message makes
// every attach to the session fail, so the daemon must send less of it. Ghostty
// itself keeps no link on this many cells.
func TestAPaneOfLinksFitsInOneMessage(t *testing.T) {
	for _, tc := range []struct {
		name          string
		cols, rows, n int
	}{
		{"a history of links", 78, 24, 330},
		{"a large screen of links", 260, 80, 90},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := vt.NewWithScrollback(tc.cols, tc.rows, 10000)
			pad := strings.Repeat("a", 2000)
			for y := range tc.n {
				var b strings.Builder
				for x := range tc.cols - 1 {
					fmt.Fprintf(&b, "\x1b]8;;http://v/%d/%d/%s\x1b\\x", y, x, pad)
				}
				b.WriteString("\x1b]8;;\x1b\\\r\n")
				if _, err := e.Write([]byte(b.String())); err != nil {
					t.Fatal(err)
				}
			}
			p := &PTY{ID: "pane", terminal: e}
			for _, packed := range []bool{true, false} {
				asked := GetTerminalStatePayload{PTYID: "pane", IncludeScrollback: true, Packed: packed}
				msg, err := terminalStateReply(p, asked, 0)
				if err != nil {
					t.Fatal(err)
				}
				if len(msg.Payload) > maxFrameBytes-2-reqIDLen {
					t.Errorf("ASSERTION: packed %v: the state is %d bytes, over one message", packed, len(msg.Payload))
				}
				var got TerminalStatePayload
				if err := msg.ParsePayload(&got); err != nil {
					t.Fatal(err)
				}
				if err := got.State.Unpack(); err != nil {
					t.Fatal(err)
				}
				if len(got.State.Screen) != tc.rows || got.State.Screen[0][0].Content != "x" {
					t.Errorf("ASSERTION: packed %v: the screen lost its text", packed)
				}
				if packed && e.CellAt(0, 0).Link.URL != "" && got.State.Screen[0][0].LinkURL == "" {
					t.Error("ASSERTION: the top of the screen lost its link")
				}
			}
		})
	}
}
