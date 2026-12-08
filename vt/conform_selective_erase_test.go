package vt_test

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A selective erase gives the cells it erases the current background, as an
// erase does. DECSED 2 used to leave them with the default background, while
// DECSED 0, DECSED 1 and DECSEL filled them.
func TestConform_SelectiveEraseBackground(t *testing.T) {
	const protectedP = "\x1b[42m\x1b[1\"qP\x1b[0\"q\x1b[41m"
	runConform(t, []conformCase{
		{
			name:  "DECSED 2 fills with the current background",
			in:    "ab\x1b[41m\x1b[?2J",
			cells: []cellWant{{x: 0, y: 0, bg: ansi.Red}, {x: 5, y: 3, bg: ansi.Red}},
		},
		{
			name:  "DECSED 2 keeps a protected cell and its background",
			in:    protectedP + "\x1b[?2J",
			want:  "P",
			cells: []cellWant{{x: 0, y: 0, content: "P", bg: ansi.Green}, {x: 1, y: 0, bg: ansi.Red}},
		},
		{
			name:  "DECSED 0 fills with the current background",
			in:    "ab\x1b[41m\x1b[1;1H\x1b[?J",
			cells: []cellWant{{x: 0, y: 0, bg: ansi.Red}, {x: 5, y: 3, bg: ansi.Red}},
		},
		{
			name:  "DECSED 1 fills with the current background",
			in:    "ab\x1b[41m\x1b[4;6H\x1b[?1J",
			cells: []cellWant{{x: 0, y: 0, bg: ansi.Red}, {x: 5, y: 3, bg: ansi.Red}},
		},
		{
			name:  "DECSEL 2 fills with the current background",
			in:    protectedP + "\x1b[?2K",
			want:  "P",
			cells: []cellWant{{x: 0, y: 0, content: "P", bg: ansi.Green}, {x: 5, y: 0, bg: ansi.Red}},
		},
		{
			name:  "ED 2 fills with the current background",
			in:    "ab\x1b[41m\x1b[2J",
			cells: []cellWant{{x: 0, y: 0, bg: ansi.Red}, {x: 5, y: 3, bg: ansi.Red}},
		},
	})
}
