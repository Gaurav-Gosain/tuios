package vt_test

import (
	"strings"
	"testing"

	"tuios.dev/vt"
)

// TestARuneAfterAPrependMarkKeepsItsCell checks that a rune after a prepend
// mark (U+0600 to U+0605) is drawn in its own cell, wherever the write is split.
// The segmenter joins the two into one cluster and measures it by the mark, as
// zero wide, so the rune used to vanish when both came in one write. An ASCII
// rune after the mark never joined it, and must still be drawn. A variation
// selector after the mark takes the same path, and so does a spacing mark after
// a combining mark that starts a cluster.
func TestARuneAfterAPrependMarkKeepsItsCell(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"0\u0605\xe80", "0\ufffd0"},
		{"0\u0600\xe80", "0\ufffd0"},
		{"0\u0605\u00e90", "0\u00e90"},
		{"0\u0605\u4e160", "0\u4e160"},
		{"0\u0600\u0661\u0662", "0\u0661\u0662"},
		{"0\u0600\u0605\u00e9", "0\u00e9"},
		{"\u0605\u00e90", "\u00e90"},
		{"0\u0605x", "0x"},
		{"0\u0605\ufe0f0", "00"},
		{"0\u0605\U0001F4680", "0\U0001F4680"},
		{"\u0308\u093fZ", "\u093fZ"},
		{"\x1b[3G\u0308\u093fZ", "  \u0308\u093fZ"},
	} {
		for split := 0; split <= len(c.in); split++ {
			emu := vt.NewEmulator(20, 2)
			stop := drain(emu)
			_, _ = emu.Write([]byte(c.in[:split]))
			_, _ = emu.Write([]byte(c.in[split:]))
			got, _, _ := strings.Cut(emu.String(), "\n")
			stop()
			_ = emu.Close()
			if got != c.want {
				t.Errorf("%q split at %d shows %q, want %q", c.in, split, got, c.want)
			}
		}
	}
}
