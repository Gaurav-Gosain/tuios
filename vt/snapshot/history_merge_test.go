package snapshot

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"tuios.dev/vt"
)

// TestASnapshotMergesIntoAHistoryThatDroppedLines: an emulator held a pane's
// history, missed output, and gets a snapshot. The two must then hold the same
// lines, also when the pane's history was full, was cleared, or was cleared
// and filled again meanwhile.
func TestASnapshotMergesIntoAHistoryThatDroppedLines(t *testing.T) {
	if _, ok := vt.NewWithScrollback(1, 1, 1).ScrollbackBase(); !ok {
		t.Skip("this backend does not number its history")
	}
	lines := func(from, n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "row%d\r\n", from+i)
		}
		return b.String()
	}
	const wipe = "\x1b[H\x1b[2J\x1b[3J"
	for _, tc := range []struct {
		name       string
		seen, away string
		limit      int
	}{
		{"room left", lines(0, 12), lines(100, 3), 0},
		{"nothing missed", lines(0, 40), "", 0},
		{"full", lines(0, 40), lines(100, 3), 0},
		{"full, and more missed than it holds", lines(0, 40), lines(100, 60), 0},
		{"more missed than the snapshot carries", lines(0, 12), lines(100, 15), 5},
		{"cleared", lines(0, 40), wipe, 0},
		{"cleared, then a few lines", lines(0, 12), wipe + lines(100, 5), 0},
		{"cleared, then filled", lines(0, 40), wipe + lines(100, 40), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, dst := vt.NewWithScrollback(10, 2, 20), vt.NewWithScrollback(10, 2, 20)
			_, _ = src.Write([]byte(tc.seen))
			_, _ = dst.Write([]byte(tc.seen))
			_, _ = src.Write([]byte(tc.away))
			if err := Apply(dst, Capture(src, 10, 2, tc.limit, dst.ScrollbackLen())); err != nil {
				t.Fatal(err)
			}
			got, want := historyText(dst), historyText(src)
			if tc.limit > 0 {
				want = want[len(want)-tc.limit:]
			}
			if !slices.Equal(got, want) {
				t.Fatalf("the history is %q, the pane's is %q", got, want)
			}
			gotBase, _ := dst.ScrollbackBase()
			srcBase, _ := src.ScrollbackBase()
			if end, srcEnd := gotBase+int64(len(got)), srcBase+int64(src.ScrollbackLen()); end != srcEnd {
				t.Fatalf("the history ends at line %d, the pane's at %d", end, srcEnd)
			}
		})
	}
}

func historyText(e vt.Terminal) []string {
	var out []string
	for i := range e.ScrollbackLen() {
		out = append(out, strings.TrimRight(e.ScrollbackLine(i).String(), " "))
	}
	return out
}
