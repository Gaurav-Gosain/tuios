package scrollclear

import (
	"strings"
	"testing"

	"tuios.dev/vt"
)

func TestKeepOnClear(t *testing.T) {
	defer SetKeep(true)
	term := vt.NewWithScrollback(20, 3, 5)
	defer term.Close()
	Apply(term)
	for _, tc := range []struct {
		keep bool
		seq  string
		want int
	}{
		{true, "\x1b[3J", 5},
		{true, Drop, 0},
		{false, "\x1b[3J", 0},
		{true, "\x1b[3J", 5},
	} {
		SetKeep(tc.keep)
		_, _ = term.Write([]byte(strings.Repeat("line\r\n", 20)))
		base, _ := term.ScrollbackBase()
		for _, b := range []byte(tc.seq + "X") {
			_, _ = term.Write([]byte{b})
		}
		after, _ := term.ScrollbackBase()
		if n := term.ScrollbackLen(); n != tc.want || after+int64(n) != base+5 || term.CellAt(0, 2).Content != "X" {
			t.Fatalf("keep %v, sequence %q, length %d, base %d after %d", tc.keep, tc.seq, n, after, base)
		}
	}
}
