package vt_test

import (
	"fmt"
	"testing"
)

// The initial, changed and reset reports for these modes were observed from
// xterm 379 on Debian 12 with its default resources. Each case starts in a
// fresh terminal: mouse modes in particular are mutually exclusive in xterm.
func TestConform_RISModeReports(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		change  string
		changed int
		reset   int
	}{
		{"?1", "h", 1, 2}, {"?6", "h", 1, 2},
		{"?7", "l", 2, 1}, {"?9", "h", 1, 2},
		{"?25", "l", 2, 1}, {"?47", "h", 1, 2},
		{"?66", "h", 1, 2}, {"?69", "h", 1, 2},
		{"?1000", "h", 1, 2}, {"?1001", "h", 1, 2},
		{"?1002", "h", 1, 2}, {"?1003", "h", 1, 2},
		{"?1004", "h", 1, 2}, {"?1005", "h", 1, 2},
		{"?1006", "h", 1, 2}, {"?1015", "h", 1, 2},
		{"?1016", "h", 1, 2}, {"?1047", "h", 1, 2},
		{"?1049", "h", 1, 2}, {"?2004", "h", 1, 2},
		{"4", "h", 1, 2}, {"20", "h", 1, 2},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			change := fmt.Sprintf("\x1b[%s%s", tc.mode, tc.change)
			query := fmt.Sprintf("\x1b[%s$p", tc.mode)
			wantChanged := fmt.Sprintf("\x1b[%s;%d$y", tc.mode, tc.changed)
			wantReset := fmt.Sprintf("\x1b[%s;%d$y", tc.mode, tc.reset)
			if got := reply(t, 80, 24, change+query); got != wantChanged {
				t.Errorf("after change: got %q, want %q", got, wantChanged)
			}
			if got := reply(t, 80, 24, change+"\x1bc"+query); got != wantReset {
				t.Errorf("after RIS: got %q, want %q", got, wantReset)
			}
		})
	}
}

// TestConform_RISStateReports covers what RIS does to the rest of the state a
// guest can query: the modes xterm does not implement, the cursor shape, and
// the colours it keeps. The xterm expectations are read from ReallyReset in
// charproc.c (xterm 412), which RIS reaches through VTReset(xw, True, True).
// For the modes xterm lacks, Ghostty's Terminal.fullReset is the reference: it
// calls modes.reset(), which puts every mode back to its default.
func TestConform_RISStateReports(t *testing.T) {
	decrqm := func(mode string, v int) string { return fmt.Sprintf("\x1b[%s;%d$y", mode, v) }
	const decrqssCursor = "\x1bP$q q\x1b\\"
	// Setting 2048 answers with the size at once (48;rows;cols;height;width t,
	// in pixels from the fallback cell size), ahead of the mode report.
	const inBandSize = "\x1b[48;24;80;480;800t"
	for _, tc := range []struct {
		name    string
		change  string
		query   string
		changed string
		reset   string
	}{
		// xterm has no synchronized output, in-band resize or colour scheme
		// notices. Ghostty's modes.reset() turns all three off.
		{"?2026", "\x1b[?2026h", "\x1b[?2026$p", decrqm("?2026", 1), decrqm("?2026", 2)},
		{"?2048", "\x1b[?2048h", "\x1b[?2048$p", inBandSize + decrqm("?2048", 1), inBandSize + decrqm("?2048", 2)},
		{"?2031", "\x1b[?2031h", "\x1b[?2031$p", decrqm("?2031", 1), decrqm("?2031", 2)},
		// ReallyReset runs InitCursorShape and SetCursorBlink(cursor_blink_i):
		// the shape and the blink go back to the resource defaults, a steady
		// block (DECSCUSR 2). Ghostty's fullReset calls setCursorStyle(.default).
		{"DECSCUSR", "\x1b[5 q", decrqssCursor, "\x1bP1$r5 q\x1b\\", "\x1bP1$r2 q\x1b\\"},
		// ReallyReset resets the ANSI palette (ResetAnsiColorRequest over
		// MAXCOLORS, the 256 colours and the special ones) but not the dynamic
		// colours of OSC 10, 11 and 12. Ghostty's fullReset also resets only
		// colors.palette.
		{"OSC 10", "\x1b]10;#102030\x1b\\", "\x1b]10;?\x1b\\", "\x1b]10;rgb:1010/2020/3030\x1b\\", "\x1b]10;rgb:1010/2020/3030\x1b\\"},
		{"OSC 11", "\x1b]11;#405060\x1b\\", "\x1b]11;?\x1b\\", "\x1b]11;rgb:4040/5050/6060\x1b\\", "\x1b]11;rgb:4040/5050/6060\x1b\\"},
		{"OSC 12", "\x1b]12;#708090\x1b\\", "\x1b]12;?\x1b\\", "\x1b]12;rgb:7070/8080/9090\x1b\\", "\x1b]12;rgb:7070/8080/9090\x1b\\"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := reply(t, 80, 24, tc.change+tc.query); got != tc.changed {
				t.Errorf("after change: got %q, want %q", got, tc.changed)
			}
			if got := reply(t, 80, 24, tc.change+"\x1bc"+tc.query); got != tc.reset {
				t.Errorf("after RIS: got %q, want %q", got, tc.reset)
			}
		})
	}
}
