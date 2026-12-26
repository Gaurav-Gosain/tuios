package vt

import (
	"strings"
	"testing"
)

func TestPrintUTF8RunClearsProtectedSpan(t *testing.T) {
	for _, tc := range []struct {
		name string
		seq  string
	}{
		{"from_col_4", "\x1b[1\"qabcdef\x1b[0\"q\x1b[1;4Héé\x1b[1;4H\x1b[?0K"},
		{"from_col_1", "\x1b[1\"qabcdef\x1b[0\"q\x1b[1;4Héé\x1b[1;1H\x1b[?0K"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := NewEmulator(10, 2)
			_, _ = e.Write([]byte(tc.seq))
			var b strings.Builder
			for x := range 6 {
				c := e.CellAt(x, 0)
				if c == nil || c.Content == "" {
					b.WriteByte(' ')
				} else {
					b.WriteString(c.Content)
				}
			}
			if b.String() != "abc  f" {
				t.Fatalf("row 0 = %q, want %q", b.String(), "abc  f")
			}
		})
	}
}
