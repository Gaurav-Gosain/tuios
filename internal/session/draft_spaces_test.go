package session

import "testing"

func TestDraftTrailingSpaces(t *testing.T) {
	for _, tc := range []struct {
		name, prompt, shown string
		gap, want           int
	}{
		{"space before break", "first \nsecond", "  second", 1, 1},
		{"blank row with spaces", "first  \n  \nsecond", "  second", 2, 1},
		{"missing blank row", "first \n \nsecond", "  second", 1, 0},
		{"changed text", "first \nsecond", "  different", 1, 0},
		{"missing indentation", "first \n second", "  second", 1, 0},
		{"extra break", "first second", "  second", 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := draftLayout{text: tc.prompt, width: 80, positions: []int{0, tc.gap}}
			if got := l.continuation("first", []string{"> first", tc.shown}, 0); got != tc.want {
				t.Errorf("got %d matching rows, want %d", got, tc.want)
			}
		})
	}
}
