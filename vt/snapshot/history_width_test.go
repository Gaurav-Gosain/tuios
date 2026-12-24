package snapshot

import (
	"strings"
	"testing"

	"tuios.dev/vt"
)

// TestASavedHistoryKeepsTheWidthOfItsRows saves a pane that has another width
// than its history was written at. A row that wrapped after a space must keep
// that space, and a row narrower than the pane must not gain any: a reader
// that joins the rows of a line, such as a copy, reads the row to its width.
//
// Negative control: with the history rows cut at their last character, or
// filled to the pane's width, the words of the joined line run together or
// drift apart.
func TestASavedHistoryKeepsTheWidthOfItsRows(t *testing.T) {
	const line = "aaaaaaaaaaaaaaaaaaa bbb"
	for _, tc := range []struct {
		name  string
		width int
	}{
		{"narrower pane", 10},
		{"same width", 20},
		{"wider pane", 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := vt.NewWithScrollback(20, 4, 100)
			_, _ = src.Write([]byte(line + "\r\n" + strings.Repeat("x\r\n", 40)))
			src.Resize(tc.width, 4)
			dst := vt.NewWithScrollback(tc.width, 4, 100)
			if err := ApplyHistory(dst, CaptureHistory(src, 100).State(100)); err != nil {
				t.Fatal(err)
			}
			var got strings.Builder
			for i := range dst.ScrollbackLen() {
				got.WriteString(rowAsWritten(dst, i))
				if wrapped, _ := dst.ScrollbackSoftWrapped(i); !wrapped {
					break
				}
			}
			if s := strings.TrimRight(got.String(), " "); s != line {
				t.Errorf("the restored line is %q, want %q", s, line)
			}
		})
	}
}

func rowAsWritten(t vt.Terminal, i int) string {
	var b strings.Builder
	for _, c := range t.ScrollbackLine(i) {
		b.WriteString(c.Content)
	}
	return b.String()
}
