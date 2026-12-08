package vt_test

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A control sequence with a parameter byte after an intermediate byte is not
// valid. The parser reads it to its final byte and does nothing with it, as the
// DEC state machine does in its "CSI ignore" state. No byte of it is text.
func TestConform_MalformedCSIIsIgnoredWhole(t *testing.T) {
	runConform(t, []conformCase{
		{
			name: "a parameter byte after an intermediate",
			in:   "ab\x1b[ 1qZ",
			want: "abZ",
		},
		{
			name:  "a minus sign in an SGR color",
			in:    "ab\x1b[48;5;-1mZ",
			want:  "abZ",
			cells: []cellWant{{x: 2, y: 0, content: "Z", bg: nil}},
		},
		{
			name: "a parameter between two intermediates",
			in:   "ab\x1b[1$2zZ",
			want: "abZ",
		},
		{
			name: "more parameter and intermediate bytes before the final",
			in:   "ab\x1b[!1;2 ?3 pZ",
			want: "abZ",
		},
		{
			name:  "the bytes arrive one at a time",
			split: []string{"ab\x1b", "[", " ", "1", ";", "q", "Z"},
			want:  "abZ",
		},
		{
			name:      "CAN ends the ignored sequence",
			in:        "ab\x1b[ 1\x18qZ",
			want:      "abqZ",
			unhandled: true,
		},
		{
			name: "ESC starts a new sequence",
			in:   "ab\x1b[ 1\x1b[2Dx",
			want: "xb",
		},
		{
			name:   "a line feed inside the ignored sequence is done",
			in:     "ab\x1b[ 1\nqZ",
			want:   "ab\n  Z",
			cursor: "3,1",
		},
		{
			name:  "the next sequence is read",
			in:    "ab\x1b[ 1q\x1b[41mZ",
			want:  "abZ",
			cells: []cellWant{{x: 2, y: 0, content: "Z", bg: ansi.Red}},
		},
		{
			name: "a character outside ASCII does not end the ignored sequence",
			in:   "ab\x1b[ 1\xc3\xa9qZ",
			want: "abZ",
		},
		{
			name: "an intermediate before the final is valid",
			in:   "ab\x1b[1 qZ",
			want: "abZ",
		},
	})
}

// A device control string with nothing in it ends at its string terminator.
// The text after it is text.
func TestConform_EmptyDCSEnds(t *testing.T) {
	runConform(t, []conformCase{
		{
			name: "an empty DCS",
			in:   "ab\x1bP\x1b\\Z",
			want: "abZ",
		},
		{
			name:  "an empty DCS, one byte at a time",
			split: []string{"ab\x1bP", "\x1b", "\\", "Z"},
			want:  "abZ",
		},
		{
			name: "an empty DCS after a control character",
			in:   "ab\x1bP\x07\x1b\\Z",
			want: "abZ",
		},
		{
			name:      "an empty DCS that ends another string",
			in:        "ab\x1b_x\x1bP\x1b\\Z",
			want:      "abZ",
			unhandled: true,
		},
		{
			name: "text after two empty DCS",
			in:   "ab\x1bP\x1b\\\x1bP\x1b\\Z",
			want: "abZ",
		},
	})
}
