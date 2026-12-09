package vt_test

import "testing"

// The emulator keeps the last character of a Write open, because the next
// Write can extend it to a longer cluster. A resize between the two Writes
// must not draw that character a second time, and the next Write must still
// be able to extend it.
func TestConform_ResizeOpenCluster(t *testing.T) {
	runConform(t, []conformCase{
		{
			name:   "a wide character is not drawn again after a narrower size",
			cols:   20,
			in:     "世界",
			resize: [][2]int{{17, 4}},
			then:   "Q",
			want:   "世界Q",
			cursor: "5,0",
		},
		{
			name:   "a wide character is not drawn again after a taller size",
			cols:   20,
			in:     "世界",
			resize: [][2]int{{20, 6}},
			then:   "Q",
			want:   "世界Q",
			cursor: "5,0",
		},
		{
			name:   "a wide character is not drawn again after a wider size",
			cols:   20,
			in:     "世",
			resize: [][2]int{{30, 4}},
			then:   "界",
			want:   "世界",
			cursor: "4,0",
		},
		{
			name:   "an emoji is not drawn again after a resize",
			cols:   20,
			in:     "😀",
			resize: [][2]int{{17, 4}},
			then:   "Q",
			want:   "😀Q",
			cursor: "3,0",
		},
		{
			name:   "a control after the resize does not draw the character again",
			cols:   20,
			in:     "世",
			resize: [][2]int{{17, 4}},
			then:   "\r\nQ",
			want:   "世\nQ",
			cursor: "1,1",
		},
		{
			name:   "a wide character that a reflow moved is not drawn again",
			cols:   10,
			in:     "xxxxxx世界",
			resize: [][2]int{{4, 4}},
			then:   "Q",
			want:   "xxxx\nxx世\n界Q",
			cursor: "3,2",
		},
		{
			name:   "a resize with no output after it changes nothing",
			cols:   20,
			in:     "世界",
			resize: [][2]int{{17, 4}},
			want:   "世界",
			cursor: "4,0",
		},
		{
			name:   "a joiner sequence continues across a resize",
			cols:   20,
			in:     "👨",
			resize: [][2]int{{17, 4}},
			then:   "\u200d👩",
			want:   "👨\u200d👩",
			cursor: "2,0",
			cells:  []cellWant{{x: 0, y: 0, content: "👨\u200d👩", width: 2}},
		},
		{
			name:   "a flag continues across a resize",
			cols:   20,
			in:     "🇺",
			resize: [][2]int{{17, 4}},
			then:   "🇸",
			want:   "🇺🇸",
			cursor: "2,0",
			cells:  []cellWant{{x: 0, y: 0, content: "🇺🇸", width: 2}},
		},
		{
			name:   "a combining mark joins its base across a resize",
			cols:   20,
			in:     "e",
			resize: [][2]int{{17, 4}},
			then:   "́",
			want:   "é",
			cursor: "1,0",
			cells:  []cellWant{{x: 0, y: 0, content: "é", width: 1}},
		},
		{
			name:   "a joiner sequence continues after a reflow moved its start",
			cols:   10,
			in:     "xxxxx👨",
			resize: [][2]int{{4, 4}},
			then:   "\u200d👩",
			want:   "xxxx\nx👨\u200d👩",
			cursor: "3,1",
			cells:  []cellWant{{x: 1, y: 1, content: "👨\u200d👩", width: 2}},
		},
	})
}
