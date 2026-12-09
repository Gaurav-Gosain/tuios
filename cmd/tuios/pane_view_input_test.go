package main

import "testing"

// TestPaneViewInputDropsTerminalStrings: a keyboard never sends an OSC,
// DCS or APC string, so a terminal answer that the output filter missed must
// not reach the pane as typed input. Keys, a lone Esc and Alt+] still pass.
func TestPaneViewInputDropsTerminalStrings(t *testing.T) {
	run := func(in string, chunk int) string {
		var f inputFilter
		var out []byte
		for len(in) > 0 {
			n := min(chunk, len(in))
			out = append(out, f.Write([]byte(in[:n]))...)
			in = in[n:]
		}
		return string(append(out, f.Flush()...))
	}
	cases := []struct{ name, in, want string }{
		{"an OSC 52 answer", "a\x1b]52;c;c2VjcmV0\x1b\\b", "ab"},
		{"an OSC 11 answer ended by BEL", "\x1b]11;rgb:0000/0000/0000\ax", "x"},
		{"a DECRQSS answer", "\x1bP1$r0m\x1b\\", ""},
		{"a kitty graphics answer", "\x1b_Gi=31;OK\x1b\\", ""},
		{"an answer and then an arrow key", "\x1b]10;rgb:ffff/ffff/ffff\x1b\\\x1b[A", "\x1b[A"},
		{"an unended string and then Enter", "\x1b]x\r", "\r"},
		{"typed text", "hello", "hello"},
		{"arrow keys", "\x1b[A\x1bOB", "\x1b[A\x1bOB"},
		{"a lone Esc", "\x1b", "\x1b"},
		{"Esc twice", "\x1b\x1b", "\x1b\x1b"},
		{"Alt+] alone", "\x1b]", "\x1b]"},
	}
	for _, c := range cases {
		for _, chunk := range []int{1 << 20, 1, 7} {
			if c.name == "Alt+] alone" && chunk != 1<<20 {
				continue
			}
			if got := run(c.in, chunk); got != c.want {
				t.Errorf("ASSERTION: %s (pieces of %d): %q reached the pane as %q, want %q", c.name, chunk, c.in, got, c.want)
			}
		}
	}
}
