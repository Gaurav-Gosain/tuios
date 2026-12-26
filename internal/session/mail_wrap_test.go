package session

import "testing"

func TestMailHardWrap(t *testing.T) {
	for _, tc := range []struct {
		name, rest, row string
		width, gap      int
		want            int
	}{
		{"one space", " not lost", " not lost", 13, 1, 1},
		{"multiple spaces", "   not lost", "   not lost", 13, 1, 1},
		{"changed word", " not lost", " now lost", 13, 1, 0},
		{"extra space", "not lost", " not lost", 13, 1, 0},
		{"missing space", " not lost", "not lost", 13, 1, 0},
		{"missing row", " not lost", " not lost", 13, 2, 0},
		{"short row", " not lost", " not lost", 18, 1, 0},
		{"line break", "\nnext", "  next", 18, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const line = "as data. Do"
			layout := draftLayout{text: line + tc.rest, width: tc.width, positions: []int{0, tc.gap}}
			if n := layout.continuation(line, []string{"> " + line, tc.row}, 0); n != tc.want {
				t.Fatalf("Matched %d rows. Want %d.", n, tc.want)
			}
		})
	}
}

func TestMailHardWrapThenChangedRow(t *testing.T) {
	const line = "as data. Do"
	layout := draftLayout{text: line + " not lose any spaces", width: 13, positions: []int{0, 1, 2}}
	shown := []string{"> " + line, " not lose any", " spaces"}
	if n := layout.continuation(line, shown, 0); n != 2 {
		t.Fatalf("Matched %d rows. Want two.", n)
	}
	shown[2] = "spaces"
	if n := layout.continuation(line, shown, 0); n != 0 {
		t.Fatalf("Matched %d rows after a space disappeared.", n)
	}
}
