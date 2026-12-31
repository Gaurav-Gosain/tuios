package main

import (
	"math/rand/v2"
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
		{"a CPR with a NUL inside", "\x1b[6\x00n", "\x00"},
		{"a CPR with a DEL inside", "\x1b[6\x7fn", ""},
		{"a DA1 with a BS inside", "\x1b[\bc", "\b"},
		{"a CPR with an extra parameter", "\x1b[6;1n", ""},
		{"a DA1 with an extra parameter", "\x1b[0;1c", ""},
		{"a DA1 with an empty parameter", "\x1b[;c", ""},
		{"an OSC 52 read with a NUL in the number", "\x1b]5\x002;c;?\a", ""},
		{"an OSC 52 read with a NUL after the ?", "\x1b]52;c;?\x00\a", ""},
		{"an OSC 10 read with a NUL after the ?", "\x1b]10;?\x00\a", ""},
		{"an OSC 4 read with a NUL after the ?", "\x1b]4;1;?\x00\a", ""},
		{"an OSC 52 read with data after the ?", "\x1b]52;c;?x\a", ""},
		{"a DECRQSS with a NUL in the head", "\x1bP\x00$qm\x1b\\", ""},
		{"a DECRQSS with a parameter", "\x1bP0$qm\x1b\\", ""},
		{"an XTGETTCAP with a NUL in the head", "\x1bP\x00+q544e\x1b\\", ""},
		{"DECID", "\x1bZ", ""},
		{"a C1 CSI as UTF-8", "\u009b6n", "6n"},
		{"a C1 OSC 52 read as UTF-8", "\u009d52;c;?\u009c", "52;c;?"},
		{"a raw C1 CSI byte", "\x9b6n", "\ufffd6n"},
		{"ENQ", "a\x05b", "ab"},
		{"an OSC 22 read", "\x1b]22;?\a", ""},
		{"an OSC 50 read", "\x1b]50;?\a", ""},
		{"XTREPORTCOLORS", "\x1b[#R", ""},
		{"a CPR with a private byte after the parameter", "\x1b[6=n", ""},
		{"S8C1T", "\x1b G", ""},
		{"an ANSI conformance level", "\x1b L\x1b M\x1b N", ""},
		{"DECSCL with 8-bit controls", "\x1b[62;0\"p", ""},
		{"a switch out of UTF-8 before a C1 CSI in a letter", "\x1b%@ě6n", "ě6n"},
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
		{"cursor moves", "\x1b[10;20H\x1b[2A\x1b[5C\x1b[?25l\x1b[?25h\x1b7\x1b8"},
		{"UTF-8 text", "héllo ✜ 日本 \U0001F600\r\n"},
		{"a 24-bit colour", "\x1b[38;2;10;20;30;48:2::1:2:3mx"},
		{"a cursor shape", "\x1b[5 q"},
		{"a cursor shape reset and a scroll region", "\x1b[0 q\x1b[1;20r"},
		{"a kitty image", "\x1b_Gq=2,a=T,f=24,s=1,v=1;AAAA\x1b\\"},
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

// TestPaneViewFilterRunsMatchTheSteps compares Write, which copies runs of
// plain bytes, with the same bytes sent through step one at a time: the
// output, the state after each piece, and whether the filter is between
// sequences.
func TestPaneViewFilterRunsMatchTheSteps(t *testing.T) {
	parts := []string{
		"plain text", "\r\n", "\t\b\x00\x05\x0e", "\x7f", "\x18", "\x1a", "\x1b", "\x1b\\", "\a", "héllo ── 日本 😀",
		"\xc2\x85\xc2\x9b6n", "\x9b", "\xc3", "\xe2\x94", "\xf0\x9f", "\xff", "\xef\xbf\xbd", "\xed\xa0\x80",
		"\x1b[31mred", "\x1b[38;2;1;2;3;48:2::1:2:3m", "\x1b[;Hx", "\x1b[2K", "\x1b[" + strings.Repeat("1", 124) + "m", "\x1b[" + strings.Repeat("1", 125) + "m", "\x1b[" + strings.Repeat("1", 126) + "m", "\x1b[" + strings.Repeat("1", 140) + "m", "\x1b[1c", "\x1b[14t", "\x1b[0x", "\x1b[6n", "\x1b[?", "\x1b[", "\x1b]2;title", "\x1b]52;c;QUJD", "\x1b]52;c;?", "\x1b]7501;", "\x1b]4;1;", "\x1b]8;;http://x",
		"\x1bPq#0~~", "\x1bP$qm", "\x1b_Ga=T,f=24;AAAA", "\x1b_Ga=q;AAAA", "\x1b_tsp", "\x1bXsos", "\x1b^pm", "\x1b G", strings.Repeat("AbC1", 80),
	}
	rng := rand.New(rand.NewPCG(7, 8))
	outputs := 0
	for round := range 20000 {
		runs, steps := queryFilter{dropStatus: round%2 == 0}, queryFilter{dropStatus: round%2 == 0}
		var in strings.Builder
		for range 1 + rng.IntN(12) {
			in.WriteString(parts[rng.IntN(len(parts))])
		}
		for rest := []byte(in.String()); len(rest) > 0; {
			n := 1 + rng.IntN(len(rest))
			got := runs.Write(rest[:n])
			var want []byte
			for _, c := range rest[:n] {
				want = steps.step(want, c)
			}
			rest = rest[n:]
			if string(got) != string(want) || runs.state != steps.state || runs.mode != steps.mode || string(runs.seq) != string(steps.seq) ||
				runs.strEsc != steps.strEsc || runs.u.need != steps.u.need || runs.u.n != steps.u.n || runs.atGround() != steps.atGround() {
				t.Fatalf("round %d, input %q: wrote %q, want %q; %+v, want %+v", round, in.String(), got, want, runs, steps)
			}
			outputs += len(got)
		}
	}
	if outputs < 100000 {
		t.Fatalf("only %d bytes passed", outputs)
	}
}

func BenchmarkPaneViewFilter(b *testing.B) {
	for name, line := range map[string]string{
		"plain":  strings.Repeat("x", 90) + "\r\n",
		"colour": "\x1b[32mok\x1b[0m line 12 the quick brown fox jumps over the lazy dog\r\n",
		"boxes":  strings.Repeat("─", 90) + "\r\n",
		"image":  "\x1b_Ga=T,f=24,s=100,v=100;" + strings.Repeat("QUJD", 1000) + "\x1b\\",
	} {
		b.Run(name, func(b *testing.B) {
			in := []byte(strings.Repeat(line, 1+32768/len(line)))
			var f queryFilter
			b.SetBytes(int64(len(in)))
			for b.Loop() {
				f.Write(in)
			}
		})
	}
}
