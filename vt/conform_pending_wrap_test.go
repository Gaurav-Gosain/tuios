package vt_test

import "testing"

// A character written in the last column leaves the cursor there with a wrap
// pending. xterm takes the pending wrap away in every erase, insert and
// delete, and in RI, so the next character goes in the last column of the same
// row. Each case fills a row of six columns, runs one sequence, and prints X.
func TestConform_PendingWrapReset(t *testing.T) {
	runConform(t, []conformCase{
		{
			name:   "EL 0 erases the last column and takes the pending wrap away",
			in:     "abcdef\x1b[KX",
			want:   "abcdeX",
			cursor: "5,0",
		},
		{
			name:   "EL 1 takes the pending wrap away",
			in:     "abcdef\x1b[1KX",
			want:   "     X",
			cursor: "5,0",
		},
		{
			name:   "EL 2 takes the pending wrap away",
			in:     "abcdef\x1b[2KX",
			want:   "     X",
			cursor: "5,0",
		},
		{
			name:   "ED 0 takes the pending wrap away",
			in:     "abcdef\x1b[JX",
			want:   "abcdeX",
			cursor: "5,0",
		},
		{
			name:   "ED 1 takes the pending wrap away",
			in:     "abcdef\x1b[1JX",
			want:   "     X",
			cursor: "5,0",
		},
		{
			name:   "ED 2 takes the pending wrap away",
			in:     "abcdef\x1b[2JX",
			want:   "     X",
			cursor: "5,0",
		},
		{
			name:   "DECSEL 2 takes the pending wrap away",
			in:     "abcdef\x1b[?2KX",
			want:   "     X",
			cursor: "5,0",
		},
		{
			name:   "DECSED 1 takes the pending wrap away",
			in:     "abcdef\x1b[?1JX",
			want:   "     X",
			cursor: "5,0",
		},
		{
			name:   "ED 3 clears only the history and keeps the pending wrap",
			in:     "abcdef\x1b[3JX",
			want:   "abcdef\nX",
			cursor: "1,1",
		},
		{
			name:   "ICH takes the pending wrap away",
			in:     "abcdef\x1b[@X",
			want:   "abcdeX",
			cursor: "5,0",
		},
		{
			name:   "DCH takes the pending wrap away",
			in:     "abcdef\x1b[PX",
			want:   "abcdeX",
			cursor: "5,0",
		},
		{
			name:   "ECH takes the pending wrap away",
			in:     "abcdef\x1b[XX",
			want:   "abcdeX",
			cursor: "5,0",
		},
		{
			name:   "IL moves the cursor to the first column",
			in:     "abcdef\x1b[LX",
			want:   "X\nabcdef",
			cursor: "1,0",
		},
		{
			name:   "DL moves the cursor to the first column",
			in:     "abcdef\x1b[MX",
			want:   "X",
			cursor: "1,0",
		},
		{
			name:   "RI takes the pending wrap away",
			in:     "\nabcdef\x1bMX",
			want:   "     X\nabcdef",
			cursor: "5,0",
		},
		{
			name:   "RI that scrolls takes the pending wrap away",
			in:     "abcdef\x1bMX",
			want:   "     X\nabcdef",
			cursor: "5,0",
		},
		{
			name:   "SU keeps the pending wrap",
			in:     "abcdef\x1b[SX",
			want:   "\nX",
			cursor: "1,1",
		},
		{
			name:   "SGR keeps the pending wrap",
			in:     "abcdef\x1b[1mX",
			want:   "abcdef\nX",
			cursor: "1,1",
		},
	})
}
