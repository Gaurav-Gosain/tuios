package vt_test

import (
	"fmt"
	"strings"
	"testing"

	"tuios.dev/vt"
)

// A scroll region that starts on the top row pushes each line it scrolls out
// into scrollback, the same as a scroll of the whole screen: text and a
// styled trailing blank survive.
func TestRegionFromTopScrollback(t *testing.T) {
	emu := vt.NewEmulator(12, 5)
	emu.SetScrollbackMaxLines(100)
	_, _ = emu.Write([]byte("\x1b[1;4r\x1b[4;1H"))
	var want []string
	for i := range 8 {
		fmt.Fprintf(emu, "\r\nline %d", i)
		want = append(want, fmt.Sprintf("line %d", i))
	}
	_, _ = emu.Write([]byte("\r\n\x1b[41mred\x1b[K\x1b[0m\r\n"))
	_, _ = emu.Write([]byte("abcdefghijklmnop\r\n\r\n\r\n\r\n"))

	var got []string
	for i := range emu.ScrollbackLen() {
		var b strings.Builder
		for _, c := range emu.ScrollbackLine(i) {
			b.WriteString(c.Content)
		}
		got = append(got, strings.TrimRight(b.String(), " "))
	}
	want = append([]string{"", "", "", ""}, want...)
	want = append(want, "red", "abcdefghijkl", "mnop")
	if strings.Join(got, "|") != strings.Join(want[:len(got)], "|") || len(got) < len(want) {
		t.Fatalf("scrollback\n got %q\nwant %q", got, want)
	}
	red := emu.ScrollbackLine(len(want) - 3)
	if len(red) < 12 || red[11].Style.Bg == nil {
		t.Fatalf("the red line lost its styled blanks: %d cells", len(red))
	}
}
