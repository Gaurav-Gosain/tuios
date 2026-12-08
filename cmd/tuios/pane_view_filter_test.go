package main

import (
	"strings"
	"testing"
)

func runFilter(in string, chunk int) string {
	var f queryFilter
	var out []byte
	for len(in) > 0 {
		n := min(chunk, len(in))
		out = append(out, f.Write([]byte(in[:n]))...)
		in = in[n:]
	}
	return string(out)
}

// TestPaneViewFilterLetsNoRequestThrough: tuios pane-view types what the
// outer terminal sends into the pane, so a request the pane prints must not
// reach that terminal, or its answer (the clipboard for an OSC 52 read)
// arrives at the pane as input. Each form below once reached the terminal.
// The other half shows that what is not a request still passes byte for byte.
func TestPaneViewFilterLetsNoRequestThrough(t *testing.T) {
	refused := []struct{ name, in, want string }{
		{"a lone ESC before a dropped DA1", "\x1b\x1b[c]52;c;?\a", "]52;c;?\a"},
		{"an OSC head abandoned at a dropped DA1", "\x1b]52;c;\x1b[c?\a", "?\a"},
		{"a CSI head abandoned at a dropped CPR", "\x1b[?\x1b[6nu", "u"},
		{"an OSC 52 read with a long selection field", "\x1b]52;" + strings.Repeat("c", 300) + ";?\a", ""},
		{"an OSC 52 read with a zero-padded number", "\x1b]052;c;?\a", ""},
		{"a CPR with a zero-padded parameter", "\x1b[06n", ""},
		{"an OSC 4 read after many entries", "\x1b]4;" + strings.Repeat("1;rgb:00/00/00;", 30) + "1;?\a", ""},
		{"an OSC 52 read cut short by CAN", "\x1b]52;c;?\x18", ""},
		{"a CPR past the CSI length cap", "\x1b[" + strings.Repeat("0", 200) + "6n", ""},
		{"a kitty query past the string head cap", "\x1b_G" + strings.Repeat("i=1,", 80) + "a=q;AAAA\x1b\\", ""},
	}
	for _, c := range refused {
		for _, chunk := range []int{1 << 20, 1, 7} {
			if got := runFilter(c.in, chunk); got != c.want {
				t.Errorf("ASSERTION: %s (pieces of %d): %q reached the outer terminal as %q, want %q", c.name, chunk, c.in, got, c.want)
			}
		}
	}

	b64 := strings.Repeat("QUJD", 200)
	passed := []struct{ name, in string }{
		{"SGR", "\x1b[1;31mred\x1b[0m"},
		{"a title", "\x1b]2;hello\a"},
		{"an 800-byte OSC 52 set", "\x1b]52;c;" + b64 + "\a"},
		{"a long OSC 4 set", "\x1b]4;" + strings.Repeat("1;rgb:00/00/00;", 30) + "1;rgb:ff/ff/ff\a"},
		{"OSC 1337", "\x1b]1337;SetUserVar=a=" + b64 + "\a"},
		{"a sixel DCS", "\x1bPq#0;2;0;0;0#0~~-\x1b\\"},
		{"an OSC 8 link", "\x1b]8;;https://example.com/" + strings.Repeat("a", 400) + "\x1b\\link\x1b]8;;\x1b\\"},
	}
	for _, c := range passed {
		for _, chunk := range []int{1 << 20, 1, 7} {
			if got := runFilter(c.in, chunk); got != c.in {
				t.Errorf("%s (pieces of %d) did not pass as written: %q became %q", c.name, chunk, c.in, got)
			}
		}
	}
}
