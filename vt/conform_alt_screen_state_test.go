package vt_test

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The scroll region and the side margins belong to the terminal, not to a
// screen: a switch to the alternate screen or back keeps them. Mode 1049 clears
// the alternate screen each time it is set, also when that screen is already
// shown.
func TestConform_AlternateScreenSharedState(t *testing.T) {
	runConform(t, []conformCase{
		{
			name:   "the scroll region stays when mode 1049 opens the alternate screen",
			in:     "\x1b[2;3r\x1b[?1049h",
			region: "0,1-6,3",
		},
		{
			name:   "the scroll region stays when mode 47 opens the alternate screen",
			in:     "\x1b[2;3r\x1b[?47h",
			region: "0,1-6,3",
		},
		{
			name: "a line feed on the alternate screen scrolls the region set before",
			in:   "\x1b[2;3r\x1b[?1049h\x1b[1;1Ha\r\nb\r\nc\r\nd",
			want: "a\nc\nd",
		},
		{
			name:   "a scroll region set on the alternate screen stays after mode 1049 is reset",
			in:     "\x1b[?1049h\x1b[2;3r\x1b[?1049l",
			region: "0,1-6,3",
		},
		{
			name:   "a scroll region set on the alternate screen stays after mode 47 is reset",
			in:     "\x1b[?47h\x1b[2;3r\x1b[?47l",
			region: "0,1-6,3",
		},
		{
			name:   "a scroll region reset on the alternate screen is reset on the main screen",
			in:     "\x1b[2;3r\x1b[?1049h\x1b[r\x1b[?1049l",
			region: "0,0-6,4",
		},
		{
			name:   "the side margins stay when the alternate screen opens",
			in:     "\x1b[?69h\x1b[2;4s\x1b[?1049h",
			region: "1,0-4,4",
		},
		{
			name:   "side margins set on the alternate screen stay after the return",
			in:     "\x1b[?1049h\x1b[?69h\x1b[2;4s\x1b[?1049l",
			region: "1,0-4,4",
		},
		{
			name:   "mode 1049 set on the alternate screen clears it",
			in:     "\x1b[?1049hold\x1b[?1049h",
			want:   "",
			cursor: "3,0",
		},
		{
			name: "mode 1049 set after mode 47 clears the alternate screen",
			in:   "\x1b[?47hold\x1b[?1049h",
			want: "",
		},
		{
			name: "mode 47 set on the alternate screen does not clear it",
			in:   "\x1b[?1049hold\x1b[?47h",
			want: "old",
		},
		{
			name:  "mode 1049 set again clears with the current background",
			in:    "\x1b[?1049hold\x1b[41m\x1b[?1049h",
			cells: []cellWant{{x: 0, y: 0, bg: ansi.Red}, {x: 5, y: 3, bg: ansi.Red}},
		},
		{
			name:  "the pen set on the alternate screen stays after mode 47 is reset",
			in:    "\x1b[?47h\x1b[41m\x1b[?47lx",
			want:  "x",
			cells: []cellWant{{x: 0, y: 0, content: "x", bg: ansi.Red}},
		},
		{
			name:  "the pen set on the alternate screen stays after mode 1047 is reset",
			in:    "\x1b[?1047h\x1b[41m\x1b[?1047lx",
			want:  "x",
			cells: []cellWant{{x: 0, y: 0, content: "x", bg: ansi.Red}},
		},
		{
			name:  "mode 1049 reset puts back the pen that mode 1049 saved",
			in:    "\x1b[?1049h\x1b[41m\x1b[?1049lx",
			want:  "x",
			cells: []cellWant{{x: 0, y: 0, content: "x"}},
		},
		{
			name:   "mode 1049 set two times keeps the main screen and its cursor",
			in:     "main\x1b[?1049hx\x1b[?1049h\x1b[?1049l",
			want:   "main",
			cursor: "4,0",
		},
	})
}
