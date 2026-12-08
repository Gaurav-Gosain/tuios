package vt_test

import (
	"strings"
	"testing"

	"tuios.dev/vt"
)

// xterm's OSC 4 takes any number of index;spec pairs ("Ps = 4 ; c ; spec",
// ctlseqs, patch 413 of 2026-12-01), and answers each "?" with its own
// OSC 4 reply.
func TestConform_OSC4ManyPairs(t *testing.T) {
	cases := []struct{ seq, want string }{
		{"\x1b]4;1;?;2;?\x1b\\", "\x1b]4;1;rgb:8080/0000/0000\x1b\\\x1b]4;2;rgb:0000/8080/0000\x1b\\"},
		{"\x1b]4;3;rgb:12/34/56;3;?\x1b\\", "\x1b]4;3;rgb:1212/3434/5656\x1b\\"},
		{"\x1b]4;3;rgb:12/34/56;4;rgb:ab/cd/ef\x1b\\\x1b]4;4;?\x07", "\x1b]4;4;rgb:abab/cdcd/efef\x07"},
		{"\x1b]4;999;?;1;?\x1b\\", "\x1b]4;1;rgb:8080/0000/0000\x1b\\"},
		{"\x1b]4;1\x1b\\", ""},
	}
	for _, c := range cases {
		term := vt.New(80, 24)
		if _, err := term.Write([]byte(c.seq + "\x1b[5n")); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		buf := make([]byte, 256)
		for !strings.HasSuffix(b.String(), "\x1b[0n") {
			n, err := term.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		_ = term.Close()
		if got := strings.TrimSuffix(b.String(), "\x1b[0n"); got != c.want {
			t.Errorf("%q replied %q, want %q", c.seq, got, c.want)
		}
	}
}
