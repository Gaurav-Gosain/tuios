package vt_test

import "testing"

// The cursor movements stop at a margin by one axis at a time, as in xterm.
// CUD stops at the bottom margin unless the cursor starts below it, and CUU
// stops at the top margin unless the cursor starts above it. The column of the
// cursor does not matter for these, and the row does not matter for CUF, CUB
// and CR.
func TestConform_CursorMovesStopAtMarginsFromOutside(t *testing.T) {
	const lr = "\x1b[?69h\x1b[3;4s"
	runConform(t, []conformCase{
		{
			name:   "CUD from above the region stops at the bottom margin",
			in:     "\x1b[2;3r\x1b[1;1H\x1b[9B",
			region: "0,1-6,3",
			cursor: "0,2",
		},
		{
			name:   "CUU from below the region stops at the top margin",
			in:     "\x1b[2;3r\x1b[4;1H\x1b[9A",
			region: "0,1-6,3",
			cursor: "0,1",
		},
		{
			name:   "CUD from below the region stops at the last row",
			in:     "\x1b[1;2r\x1b[3;1H\x1b[9B",
			region: "0,0-6,2",
			cursor: "0,3",
		},
		{
			name:   "CUU from above the region stops at the first row",
			in:     "\x1b[3;4r\x1b[2;1H\x1b[9A",
			region: "0,2-6,4",
			cursor: "0,0",
		},
		{
			name:   "CNL from above the region stops at the bottom margin",
			in:     "\x1b[2;3r\x1b[1;3H\x1b[9E",
			region: "0,1-6,3",
			cursor: "0,2",
		},
		{
			name:   "CPL from below the region stops at the top margin",
			in:     "\x1b[2;3r\x1b[4;3H\x1b[9F",
			region: "0,1-6,3",
			cursor: "0,1",
		},
		{
			name:   "CUD stops at the bottom margin with the column outside the side margins",
			in:     lr + "\x1b[2;3r\x1b[2;6H\x1b[9B",
			region: "2,1-4,3",
			cursor: "5,2",
		},
		{
			name:   "CUF from left of the side margins stops at the right margin",
			in:     lr + "\x1b[1;1H\x1b[9C",
			region: "2,0-4,4",
			cursor: "3,0",
		},
		{
			name:   "CUB from right of the side margins stops at the left margin",
			in:     lr + "\x1b[1;6H\x1b[9D",
			region: "2,0-4,4",
			cursor: "2,0",
		},
		{
			name:   "CUF from right of the side margins stops at the last column",
			in:     lr + "\x1b[1;5H\x1b[9C",
			region: "2,0-4,4",
			cursor: "5,0",
		},
		{
			name:   "CUB from left of the side margins stops at the first column",
			in:     lr + "\x1b[1;2H\x1b[9D",
			region: "2,0-4,4",
			cursor: "0,0",
		},
		{
			name:   "CUF stops at the right margin with the row outside the region",
			in:     lr + "\x1b[2;3r\x1b[1;3H\x1b[9C",
			region: "2,1-4,3",
			cursor: "3,0",
		},
		{
			name:   "BS from right of the side margins stops at the left margin",
			in:     lr + "\x1b[1;6H\b\b\b\b\b",
			region: "2,0-4,4",
			cursor: "2,0",
		},
	})
}

// CR goes to the left margin when the cursor is at it or right of it, and to
// the first column when the cursor is left of it. The row does not matter.
func TestConform_CarriageReturnWithSideMargins(t *testing.T) {
	const lr = "\x1b[?69h\x1b[3;4s"
	runConform(t, []conformCase{
		{
			name:   "CR inside the side margins goes to the left margin",
			in:     lr + "\x1b[1;4H\r",
			cursor: "2,0",
		},
		{
			name:   "CR right of the side margins goes to the left margin",
			in:     lr + "\x1b[1;6H\r",
			cursor: "2,0",
		},
		{
			name:   "CR left of the side margins goes to the first column",
			in:     lr + "\x1b[1;2H\r",
			cursor: "0,0",
		},
		{
			name:   "CR with the row outside the region goes to the left margin",
			in:     lr + "\x1b[2;3r\x1b[1;4H\r",
			cursor: "2,0",
		},
		{
			name:   "NEL right of the side margins goes to the left margin",
			in:     lr + "\x1b[1;6H\x1bE",
			cursor: "2,1",
		},
		{
			name:   "CNL with the row outside the region goes to the left margin",
			in:     lr + "\x1b[3;4r\x1b[1;6H\x1b[E",
			cursor: "2,1",
		},
		{
			name:   "CR in origin mode goes to the left margin",
			in:     lr + "\x1b[?6h\x1b[1;2H\r",
			cursor: "2,0",
		},
	})
}

// Text wraps to the left margin from any column. It wraps at the right margin
// unless the cursor starts right of it, and then it wraps at the last column.
func TestConform_AutowrapOutsideTheSideMargins(t *testing.T) {
	const lr = "\x1b[?69h\x1b[3;4s"
	runConform(t, []conformCase{
		{
			name:   "text right of the side margins wraps to the left margin",
			in:     lr + "\x1b[1;5Habc",
			want:   "    ab\n  c",
			cursor: "3,1",
		},
		{
			name:   "text left of the side margins wraps at the right margin",
			in:     lr + "\x1b[1;1Habcde",
			want:   "abcd\n  e",
			cursor: "3,1",
		},
		{
			name:   "text inside the side margins wraps inside them",
			in:     lr + "\x1b[1;3Habc",
			want:   "  ab\n  c",
			cursor: "3,1",
		},
		{
			name:   "with autowrap off the cursor stays at the right margin",
			in:     lr + "\x1b[?7l\x1b[1;3Habcd",
			want:   "  ad",
			cursor: "3,0",
		},
		{
			name:   "with autowrap off the cursor stays in the last column",
			in:     "\x1b[?7labcdefgh",
			want:   "abcdeh",
			cursor: "5,0",
		},
		{
			name:   "a wide character right of the side margins wraps to the left margin",
			in:     lr + "\x1b[1;6H世",
			want:   "\n  世",
			cursor: "3,1",
		},
		{
			name:   "a character widened in the last column wraps to the left margin",
			in:     lr + "\x1b[1;6H1\ufe0f\u20e3",
			want:   "\n  1\ufe0f\u20e3",
			cursor: "3,1",
		},
		{
			name:   "a character widened in a later write wraps to the left margin",
			split:  []string{lr + "\x1b[1;6H\u200b", "1", "\ufe0f\u20e3"},
			want:   "\n  1\ufe0f\u20e3",
			cursor: "3,1",
		},
		{
			name:   "a character widened after a run of text wraps to the left margin",
			in:     lr + "\x1b[1;5Ha#\ufe0fb",
			want:   "    a\n  #\ufe0f\n  b",
			cursor: "3,2",
		},
	})
}

// ICH and DCH look only at the side margins. A cursor above or below the top
// and bottom margins still inserts and deletes.
func TestConform_InsertDeleteCharsOutsideTheRegion(t *testing.T) {
	runConform(t, []conformCase{
		{
			name: "ICH above the region",
			in:   "abcdef\x1b[2;3r\x1b[@",
			want: " abcde",
		},
		{
			name: "DCH above the region",
			in:   "abcdef\x1b[2;3r\x1b[P",
			want: "bcdef",
		},
		{
			name: "ICH below the region",
			in:   "\x1b[4;1Habcdef\x1b[1;2r\x1b[4;2H\x1b[2@",
			want: "\n\n\na  bcd",
		},
		{
			name: "DCH below the region",
			in:   "\x1b[4;1Habcdef\x1b[1;2r\x1b[4;2H\x1b[2P",
			want: "\n\n\nadef",
		},
		{
			name: "ICH inside the region",
			in:   "abcdef\x1b[1;2r\x1b[@",
			want: " abcde",
		},
		{
			name: "IRM insert above the region",
			in:   "abcdef\x1b[2;3r\x1b[4hX",
			want: "Xabcde",
		},
		{
			name: "ICH outside the side margins does nothing",
			in:   "abcdef\x1b[?69h\x1b[3;4s\x1b[1;1H\x1b[@",
			want: "abcdef",
		},
		{
			name: "IL above the region does nothing",
			in:   "abcdef\x1b[2;3r\x1b[L",
			want: "abcdef",
		},
	})
}
