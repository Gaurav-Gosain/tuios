// Package ttymode reads and sets the mode of a terminal, and holds the bytes
// that undo what tuios turns on. It imports little, so a process that only
// waits can use it and stay small.
package ttymode

// ResetSequence puts the terminal back in a clean state: it undoes the modes a
// tuios client turns on and leaves the alternate screen.
//
// It must not clear anything. Bubble Tea has already left the alternate
// screen when this runs, so the host shows what it showed before tuios
// started. RIS (ESC c) would erase that screen again, and kitty and ghostty
// also drop the whole scrollback on it. DECSTR, the soft reset, puts the modes, margins, pen and
// character sets back without touching a cell.
const ResetSequence = "\033[!p" +
	"\033[?1000l" +
	"\033[?1002l" +
	"\033[?1003l" +
	"\033[?1004l" +
	"\033[?1006l" +
	"\033[?1016l" +
	"\033[?2004l" +
	"\033[?2031l" +
	"\033[?25h" +
	"\033[0 q" +
	"\033[?7h" +
	"\033]22;default\033\\" +
	"\033[?47l" +
	"\033[0m" +
	"\r\n" // Clean line ending

// Forced undoes the modes of a client that ended with its frame on the screen.
const Forced = "\x18\x1b[<1u\x1b[>4m\x1b[?1049l" + ResetSequence
