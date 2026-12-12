package openedcopy

import (
	"strings"
	"testing"
)

func TestSafeNameChecksTheNameAgainAfterTheCut(t *testing.T) {
	for _, c := range []struct{ name, want string }{
		{strings.Repeat(".", 180) + "0000000000000000", "file"},
		{strings.Repeat("a", 170) + strings.Repeat(".", 20) + ".0000000000000000", strings.Repeat("a", 170)},
		{strings.Repeat("a", 175) + strings.Repeat(" ", 10) + ".txt", strings.Repeat("a", 175) + ".txt"},
		{strings.Repeat("a", 200) + ".pdf", strings.Repeat("a", 176) + ".pdf"},
		{"CON" + strings.Repeat(" ", 200) + "x", "_CON"},
		{"AUX" + strings.Repeat(" ", 180) + ".txt", "_AUX.txt"},
		{strings.Repeat(".", 170) + strings.Repeat(" ", 20) + ".txt", "file.txt"},
	} {
		if got := SafeName(c.name); got != c.want {
			t.Errorf("SafeName(%d bytes) = %q, want %q", len(c.name), got, c.want)
		}
	}
}
